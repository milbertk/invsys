package blinvoicereceived

import (
	"bytes"
	"errors"
	"fmt"
	"net/mail"
	"sort"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/milbertk/invsys/dataBasesLedger/invoicereceived"
)

// Reading a mailbox (IMAP or POP3), always read only: invsys never deletes,
// moves or marks a message (IMAP uses BODY.PEEK and a read-only SELECT;
// POP3 never sends DELE). What was read is remembered in the database:
//   - IMAP: UIDVALIDITY + the highest UID read (tbl_inv_mailbox_state).
//   - POP3: the UIDL of every message read (tbl_inv_received_email).
// The first read of a mailbox only takes the e-mails of the last
// INVSYS_MAILBOX_FIRST_DAYS days.

// fetchedMessage is one message of the mailbox.
type fetchedMessage struct {
	UID  string
	Raw  []byte // nil when skipped
	Skip string // why it was skipped (too big, too old)
}

// readMailbox reads the new messages and calls handle for each one, in
// order. When handle fails the reading stops (the message is read again
// next time).
func readMailbox(cs connSettings, key string, s Settings, handle func(fetchedMessage) error) (int, error) {
	if cs.Protocol == ProtocolPOP3 {
		return readPOP3(cs, key, s, handle)
	}
	return readIMAP(cs, key, s, handle)
}

// testMailbox connects, logs in and counts the messages of the folder.
func testMailbox(cs connSettings, s Settings) (int, error) {
	if cs.Protocol == ProtocolPOP3 {
		p, err := dialPOP3(cs, s.AllowInsecure)
		if err != nil {
			return 0, err
		}
		defer p.Close()
		return p.count()
	}
	c, err := dialIMAP(cs, s.AllowInsecure)
	if err != nil {
		return 0, err
	}
	defer closeIMAP(c)
	sel, err := c.Select(cs.Folder, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		return 0, fmt.Errorf("no such folder %q: %w", cs.Folder, err)
	}
	return int(sel.NumMessages), nil
}

// ---- IMAP --------------------------------------------------------------

func dialIMAP(cs connSettings, allowPrivate bool) (*imapclient.Client, error) {
	options := &imapclient.Options{TLSConfig: tlsConfig(cs.Host), Dialer: safeDialer(allowPrivate)}
	addr := address(cs.Host, cs.Port)
	var c *imapclient.Client
	var err error
	switch cs.Security {
	case SecuritySSL:
		c, err = imapclient.DialTLS(addr, options)
	case SecurityStartTLS:
		c, err = imapclient.DialStartTLS(addr, options)
	case SecurityNone:
		if !allowPrivate {
			return nil, errors.New("a mail server without TLS is not allowed")
		}
		c, err = imapclient.DialInsecure(addr, options)
	default:
		return nil, fmt.Errorf("unknown security %q", cs.Security)
	}
	if err != nil {
		return nil, err
	}
	if err := c.Login(cs.Username, cs.Password).Wait(); err != nil {
		c.Close()
		return nil, fmt.Errorf("authentication failed: %w", err)
	}
	return c, nil
}

func closeIMAP(c *imapclient.Client) {
	done := make(chan struct{})
	go func() {
		_ = c.Logout().Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
	_ = c.Close()
}

func readIMAP(cs connSettings, key string, s Settings, handle func(fetchedMessage) error) (int, error) {
	c, err := dialIMAP(cs, s.AllowInsecure)
	if err != nil {
		return 0, err
	}
	watchdog := time.AfterFunc(checkTimeout, func() { _ = c.Close() })
	defer watchdog.Stop()
	defer closeIMAP(c)

	sel, err := c.Select(cs.Folder, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		return 0, fmt.Errorf("no such folder %q: %w", cs.Folder, err)
	}
	state, err := invoicereceived.SelectMailboxState(key)
	if err != nil {
		return 0, err
	}
	var lastUID uint32
	first := state == nil || state.UIDValidity == nil || uint32(*state.UIDValidity) != sel.UIDValidity
	criteria := &imap.SearchCriteria{}
	if first {
		criteria.Since = time.Now().AddDate(0, 0, -s.FirstDays)
	} else {
		lastUID = uint32(state.LastUID)
		var set imap.UIDSet
		set.AddRange(imap.UID(lastUID+1), 0) // lastUID+1 : *
		criteria.UID = []imap.UIDSet{set}
	}
	data, err := c.UIDSearch(criteria, nil).Wait()
	if err != nil {
		return 0, fmt.Errorf("search failed: %w", err)
	}

	uids := []imap.UID{}
	for _, uid := range data.AllUIDs() {
		if uint32(uid) > lastUID {
			uids = append(uids, uid)
		}
	}
	sort.Slice(uids, func(i, j int) bool { return uids[i] < uids[j] })

	if len(uids) == 0 {
		if first {
			position := uint32(0)
			if sel.UIDNext > 0 {
				position = uint32(sel.UIDNext) - 1
			}
			return 0, invoicereceived.SaveIMAPPosition(key, sel.UIDValidity, position)
		}
		return 0, nil
	}

	names := make([]string, len(uids))
	for i, uid := range uids {
		names[i] = imapUID(sel.UIDValidity, uid)
	}
	known, err := invoicereceived.SelectKnownUIDs(key, names)
	if err != nil {
		return 0, err
	}
	if len(uids) > s.MaxPerCheck {
		uids = uids[:s.MaxPerCheck]
	}

	sizes := map[imap.UID]int64{}
	sizeData, err := c.Fetch(imap.UIDSetNum(uids...), &imap.FetchOptions{UID: true, RFC822Size: true}).Collect()
	if err != nil {
		return 0, fmt.Errorf("fetch failed: %w", err)
	}
	for _, m := range sizeData {
		sizes[m.UID] = m.RFC822Size
	}

	read := 0
	processed := lastUID
	defer func() {
		// Saved only when something was read: a first read that failed at its
		// first message stays a "first read" (last N days) next time.
		if processed > lastUID {
			_ = invoicereceived.SaveIMAPPosition(key, sel.UIDValidity, processed)
		}
	}()
	section := &imap.FetchItemBodySection{Peek: true}
	for _, uid := range uids {
		name := imapUID(sel.UIDValidity, uid)
		if known[name] {
			processed = uint32(uid)
			continue
		}
		message := fetchedMessage{UID: name}
		if sizes[uid] > s.MaxEmailBytes {
			message.Skip = fmt.Sprintf("bigger than %d MB", s.MaxEmailBytes/1024/1024)
		} else {
			bodies, err := c.Fetch(imap.UIDSetNum(uid), &imap.FetchOptions{UID: true, BodySection: []*imap.FetchItemBodySection{section}}).Collect()
			if err != nil {
				return read, fmt.Errorf("fetch failed: %w", err)
			}
			if len(bodies) == 0 {
				processed = uint32(uid) // deleted meanwhile
				continue
			}
			message.Raw = bodies[0].FindBodySection(section)
		}
		if err := handle(message); err != nil {
			return read, err
		}
		read++
		processed = uint32(uid)
	}
	return read, nil
}

func imapUID(validity uint32, uid imap.UID) string {
	return fmt.Sprintf("%d:%d", validity, uint32(uid))
}

// ---- POP3 --------------------------------------------------------------

func readPOP3(cs connSettings, key string, s Settings, handle func(fetchedMessage) error) (int, error) {
	p, err := dialPOP3(cs, s.AllowInsecure)
	if err != nil {
		return 0, err
	}
	watchdog := time.AfterFunc(checkTimeout, func() { _ = p.conn.Close() })
	defer watchdog.Stop()
	defer p.Close()

	messages, err := p.list()
	if err != nil {
		return 0, err
	}
	uids := make([]string, len(messages))
	for i, m := range messages {
		uids[i] = m.UID
	}
	known, err := invoicereceived.SelectKnownUIDs(key, uids)
	if err != nil {
		return 0, err
	}
	unknown := []pop3Message{}
	for _, m := range messages {
		if !known[m.UID] {
			unknown = append(unknown, m)
		}
	}
	// Newest first (POP3 numbers follow the arrival order).
	sort.Slice(unknown, func(i, j int) bool { return unknown[i].Num > unknown[j].Num })

	cutoff := time.Now().AddDate(0, 0, -s.FirstDays)
	old := fmt.Sprintf("older than %d days (first read of the mailbox)", s.FirstDays)
	read, downloaded := 0, 0
	olderReached := false
	for _, m := range unknown {
		message := fetchedMessage{UID: m.UID}
		switch {
		case olderReached:
			message.Skip = old
		case downloaded >= s.MaxPerCheck:
			return read, nil // the rest next time
		case m.Size > s.MaxEmailBytes:
			message.Skip = fmt.Sprintf("bigger than %d MB", s.MaxEmailBytes/1024/1024)
		default:
			if header, err := p.top(m.Num); err == nil {
				if parsed, err := mail.ReadMessage(bytes.NewReader(header)); err == nil {
					if date, err := parsed.Header.Date(); err == nil && date.Before(cutoff) {
						olderReached = true
						message.Skip = old
					}
				}
			}
			if message.Skip == "" {
				raw, err := p.retr(m.Num, s.MaxEmailBytes)
				if errors.Is(err, errPOP3TooBig) {
					message.Skip = fmt.Sprintf("bigger than %d MB", s.MaxEmailBytes/1024/1024)
				} else if err != nil {
					return read, fmt.Errorf("download failed: %w", err)
				} else {
					message.Raw = raw
					downloaded++
				}
			}
		}
		if err := handle(message); err != nil {
			return read, err
		}
		read++
	}
	return read, nil
}
