package blinvoicereceived

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/milbertk/invsys/dataBasesLedger/invoicereceived"
)

// ---- a fake POP3 server (read only checks) ---------------------------------

type fakePOP3 struct {
	messages []string // message n = messages[n-1]
	uids     []string
	user     string
	password string
	commands []string
}

func (f *fakePOP3) serve(t *testing.T) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go f.handle(conn)
		}
	}()
	return ln.Addr().String(), func() { ln.Close() }
}

func (f *fakePOP3) handle(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	write := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
	multi := func(lines []string) {
		for _, line := range lines {
			if strings.HasPrefix(line, ".") {
				line = "." + line
			}
			write(line)
		}
		write(".")
	}
	write("+OK fake POP3 ready")
	authed := false
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		cmd := strings.ToUpper(fields[0])
		f.commands = append(f.commands, cmd)
		num := func() int {
			n := 0
			if len(fields) > 1 {
				fmt.Sscan(fields[1], &n)
			}
			return n
		}
		switch {
		case cmd == "USER":
			write("+OK")
		case cmd == "PASS":
			if strings.TrimPrefix(line, fields[0]+" ") == f.password {
				authed = true
				write("+OK logged in")
			} else {
				write("-ERR [AUTH] invalid credentials")
			}
		case cmd == "QUIT":
			write("+OK bye")
			return
		case !authed:
			write("-ERR log in first")
		case cmd == "STAT":
			write(fmt.Sprintf("+OK %d 100", len(f.messages)))
		case cmd == "UIDL":
			write("+OK")
			lines := []string{}
			for i, uid := range f.uids {
				lines = append(lines, fmt.Sprintf("%d %s", i+1, uid))
			}
			multi(lines)
		case cmd == "LIST":
			write("+OK")
			lines := []string{}
			for i, m := range f.messages {
				lines = append(lines, fmt.Sprintf("%d %d", i+1, len(m)))
			}
			multi(lines)
		case cmd == "TOP" || cmd == "RETR":
			n := num()
			if n < 1 || n > len(f.messages) {
				write("-ERR no such message")
				continue
			}
			write("+OK")
			body := strings.Split(strings.ReplaceAll(f.messages[n-1], "\r\n", "\n"), "\n")
			if cmd == "TOP" {
				head := []string{}
				for _, l := range body {
					if l == "" {
						break
					}
					head = append(head, l)
				}
				body = head
			}
			multi(body)
		default:
			write("-ERR not allowed in this fake server: " + cmd)
		}
	}
}

func TestPOP3Client(t *testing.T) {
	old := "From: a@b.cr\r\nDate: Mon, 01 Jan 2024 10:00:00 -0600\r\nSubject: old\r\n\r\nold body\r\n"
	recent := "From: a@b.cr\r\nDate: " + "Mon, 01 Dec 2025 10:00:00 -0600" + "\r\nSubject: new\r\n\r\n.line with a dot\r\nend\r\n"
	fake := &fakePOP3{messages: []string{old, recent}, uids: []string{"uid-old", "uid-new"}, password: "secret pass"}
	addr, stop := fake.serve(t)
	defer stop()
	host, port, _ := net.SplitHostPort(addr)
	var p int
	fmt.Sscan(port, &p)

	cs := connSettings{Protocol: ProtocolPOP3, Host: host, Port: p, Security: SecurityNone, Username: "u", Password: "secret pass"}
	conn, err := dialPOP3(cs, true)
	if err != nil {
		t.Fatal(err)
	}
	messages, err := conn.list()
	if err != nil || len(messages) != 2 || messages[1].UID != "uid-new" || messages[1].Size == 0 {
		t.Fatalf("list: %v %+v", err, messages)
	}
	header, err := conn.top(2)
	if err != nil || !strings.Contains(string(header), "Subject: new") || strings.Contains(string(header), "end") {
		t.Fatalf("top: %v %q", err, header)
	}
	raw, err := conn.retr(2, 1024)
	if err != nil || !strings.Contains(string(raw), "\r\n.line with a dot\r\n") {
		t.Fatalf("retr (dot-stuffing): %v %q", err, raw)
	}
	if _, err := conn.retr(2, 20); !errors.Is(err, errPOP3TooBig) {
		t.Fatalf("size limit: %v", err)
	}
	// The connection still works after a too big message.
	if n, err := conn.count(); err != nil || n != 2 {
		t.Fatalf("stat after limit: %v %d", err, n)
	}
	conn.Close()
	for _, c := range fake.commands {
		if c == "DELE" {
			t.Fatal("invsys must never delete a message")
		}
	}

	cs.Password = "wrong"
	if _, err := dialPOP3(cs, true); err == nil || strings.Contains(err.Error(), "wrong") {
		t.Fatalf("bad password must fail without showing it: %v", err)
	}
	// A private address is refused without INVSYS_MAILBOX_ALLOW_INSECURE.
	cs.Password = "secret pass"
	if _, err := dialPOP3(cs, false); err == nil || !strings.Contains(friendlyError(err), "private or local network") {
		t.Fatalf("private address: %v", err)
	}
}

// ---- settings --------------------------------------------------------------

func TestNormalizeMailboxInput(t *testing.T) {
	s := Settings{}
	enc := "v1:saved"
	host := "imap.miempresa.cr"
	user := "facturas@miempresa.cr"
	saved := &invoicereceived.MailboxConfigS{Mode: "OWN", Protocol: "IMAP", Host: &host, Username: &user, Security: "SSL", PasswordEnc: &enc, Folder: "INBOX"}

	in, kept, err := normalizeInput(MailboxInput{Mode: "own", Protocol: "imap", Host: " IMAP.miempresa.cr ", Username: user}, saved, s)
	if err != nil || kept == nil || *kept != enc || in.Port != 993 || in.Security != "SSL" || in.Folder != "INBOX" || in.Host != host {
		t.Fatalf("same server keeps the password: %v %+v", err, in)
	}
	if _, _, err := normalizeInput(MailboxInput{Mode: "OWN", Protocol: "IMAP", Host: "evil.example.com", Username: user}, saved, s); err == nil {
		t.Fatal("another server must ask for the password again")
	}
	in, _, err = normalizeInput(MailboxInput{Mode: "OWN", Protocol: "POP3", Host: "pop.miempresa.cr", Security: "STARTTLS", Username: user, Password: "x", Folder: "Facturas"}, nil, s)
	if err != nil || in.Port != 110 || in.Folder != "INBOX" {
		t.Fatalf("POP3: %v %+v", err, in)
	}
	for _, bad := range []MailboxInput{
		{Mode: "SOMETHING"},
		{Mode: "OWN", Protocol: "SMTP", Host: host, Username: user, Password: "x"},
		{Mode: "OWN", Protocol: "IMAP", Host: "http://bad host", Username: user, Password: "x"},
		{Mode: "OWN", Protocol: "IMAP", Host: host, Username: "", Password: "x"},
		{Mode: "OWN", Protocol: "IMAP", Host: host, Username: user, Password: "x", Port: 70000},
		{Mode: "OWN", Protocol: "IMAP", Host: host, Username: user, Password: "x", Security: "NONE"},
		{Mode: "OWN", Protocol: "IMAP", Host: "localhost", Username: user, Password: "x"},
	} {
		if _, _, err := normalizeInput(bad, nil, s); err == nil {
			t.Fatalf("must fail: %+v", bad)
		}
	}
	// OFF keeps the saved own mailbox (switching back is easy).
	in, kept, err = normalizeInput(MailboxInput{Mode: "off"}, saved, s)
	if err != nil || in.Mode != "OFF" || in.Host != host || kept == nil {
		t.Fatalf("OFF: %v %+v", err, in)
	}
}

func TestAlephKMailboxSettings(t *testing.T) {
	t.Setenv("INVSYS_ALEPH_MAILBOX_ADDRESS", "")
	t.Setenv("INVSYS_ALEPH_MAILBOX_HOST", "")
	if box, reason := LoadAlephKMailbox(); box != nil || !strings.Contains(reason, "INVSYS_ALEPH_MAILBOX_HOST") {
		t.Fatalf("not configured: %v %s", box, reason)
	}
	if _, _, err := normalizeInput(MailboxInput{Mode: "ALEPHK"}, nil, Settings{}); !errors.Is(err, ErrAlephKUnavailable) {
		t.Fatalf("ALEPHK without the shared mailbox: %v", err)
	}
	t.Setenv("INVSYS_ALEPH_MAILBOX_ADDRESS", "facturas@aleph-k.com")
	t.Setenv("INVSYS_ALEPH_MAILBOX_HOST", "imap.aleph-k.com")
	t.Setenv("INVSYS_ALEPH_MAILBOX_USER", "facturas@aleph-k.com")
	t.Setenv("INVSYS_ALEPH_MAILBOX_PASSWORD", "x")
	t.Setenv("INVSYS_ALEPH_MAILBOX_PROTOCOL", "pop3")
	box, reason := LoadAlephKMailbox()
	if box == nil || box.Conn.Port != 995 || box.Conn.Protocol != "POP3" {
		t.Fatalf("configured: %v %s", box, reason)
	}
	if in, _, err := normalizeInput(MailboxInput{Mode: "alephk"}, nil, Settings{}); err != nil || in.Mode != "ALEPHK" {
		t.Fatalf("ALEPHK: %v", err)
	}
	if strings.Contains(Summary(), "x)") || !strings.Contains(Summary(), "facturas@aleph-k.com") {
		t.Fatalf("summary: %s", Summary())
	}
}

func TestMailboxKeyAndPrivateIPs(t *testing.T) {
	a := ownMailboxKey("C1", connSettings{Protocol: "IMAP", Host: "imap.a.cr", Port: 993, Username: "u", Folder: "INBOX"})
	b := ownMailboxKey("C1", connSettings{Protocol: "IMAP", Host: "IMAP.A.CR", Port: 993, Username: "u", Folder: "INBOX"})
	c := ownMailboxKey("C1", connSettings{Protocol: "IMAP", Host: "imap.a.cr", Port: 993, Username: "other", Folder: "INBOX"})
	if a != b || a == c || !strings.HasPrefix(a, "OWN:C1:") || len(a) > 160 {
		t.Fatalf("keys: %s %s %s", a, b, c)
	}
	for _, ip := range []string{"127.0.0.1", "10.1.2.3", "192.168.100.110", "172.16.0.1", "169.254.169.254", "::1", "0.0.0.0", "100.64.0.1"} {
		if !isPrivateIP(net.ParseIP(ip)) {
			t.Fatalf("%s must be private", ip)
		}
	}
	for _, ip := range []string{"8.8.8.8", "142.250.1.108", "2607:f8b0::1"} {
		if isPrivateIP(net.ParseIP(ip)) {
			t.Fatalf("%s must be public", ip)
		}
	}
}
