package blinvoicereceived

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// A small POP3 client (RFC 1939 + STLS RFC 2595), read only: invsys never
// sends DELE, so the messages stay in the mailbox. Written here (no library)
// to have time limits on every command and a size limit on every message.

type pop3Conn struct {
	conn net.Conn
	r    *bufio.Reader
}

type pop3Message struct {
	Num  int
	UID  string
	Size int64
}

var errPOP3TooBig = errors.New("message bigger than the limit")

// dialPOP3 connects, (optionally) upgrades to TLS and logs in.
func dialPOP3(cs connSettings, allowPrivate bool) (*pop3Conn, error) {
	dialer := safeDialer(allowPrivate)
	addr := address(cs.Host, cs.Port)
	var conn net.Conn
	var err error
	if cs.Security == SecuritySSL {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, tlsConfig(cs.Host))
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return nil, err
	}
	p := &pop3Conn{conn: conn, r: bufio.NewReader(conn)}
	if _, err := p.readLine(); err != nil { // greeting
		conn.Close()
		return nil, err
	}
	if cs.Security == SecurityStartTLS {
		if _, err := p.cmd("STLS"); err != nil {
			conn.Close()
			return nil, fmt.Errorf("STARTTLS not accepted by the server: %w", err)
		}
		tlsConn := tls.Client(conn, tlsConfig(cs.Host))
		_ = tlsConn.SetDeadline(time.Now().Add(commandTimeout))
		if err := tlsConn.Handshake(); err != nil {
			conn.Close()
			return nil, err
		}
		p.conn = tlsConn
		p.r = bufio.NewReader(tlsConn)
	}
	if _, err := p.cmd("USER " + cs.Username); err != nil {
		p.Close()
		return nil, fmt.Errorf("authentication failed: %w", err)
	}
	if _, err := p.cmdSecret("PASS", cs.Password); err != nil {
		p.Close()
		return nil, fmt.Errorf("authentication failed: %w", err)
	}
	return p, nil
}

func (p *pop3Conn) Close() {
	if p == nil || p.conn == nil {
		return
	}
	_ = p.conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = p.conn.Write([]byte("QUIT\r\n"))
	_, _ = p.r.ReadString('\n')
	_ = p.conn.Close()
}

func (p *pop3Conn) readLine() (string, error) {
	_ = p.conn.SetDeadline(time.Now().Add(commandTimeout))
	line, err := p.r.ReadString('\n')
	if err != nil {
		return "", err
	}
	line = strings.TrimRight(line, "\r\n")
	if strings.HasPrefix(line, "+OK") {
		return strings.TrimSpace(strings.TrimPrefix(line, "+OK")), nil
	}
	if strings.HasPrefix(line, "-ERR") {
		return "", fmt.Errorf("-ERR %s", strings.TrimSpace(strings.TrimPrefix(line, "-ERR")))
	}
	return "", fmt.Errorf("unexpected POP3 answer")
}

func (p *pop3Conn) cmd(command string) (string, error) {
	_ = p.conn.SetDeadline(time.Now().Add(commandTimeout))
	if _, err := p.conn.Write([]byte(command + "\r\n")); err != nil {
		return "", err
	}
	return p.readLine()
}

// cmdSecret sends a command with a secret argument (never in an error).
func (p *pop3Conn) cmdSecret(command, secret string) (string, error) {
	line, err := p.cmd(command + " " + secret)
	if err != nil && strings.Contains(err.Error(), secret) && secret != "" {
		err = errors.New("-ERR authentication failed")
	}
	return line, err
}

// readMulti reads a multi-line answer (dot-stuffing removed) up to max bytes.
func (p *pop3Conn) readMulti(max int64) ([]byte, error) {
	var buf bytes.Buffer
	tooBig := false
	for {
		_ = p.conn.SetDeadline(time.Now().Add(commandTimeout))
		line, err := p.r.ReadBytes('\n')
		if err != nil {
			return nil, err
		}
		trimmed := bytes.TrimRight(line, "\r\n")
		if bytes.Equal(trimmed, []byte(".")) {
			break
		}
		if bytes.HasPrefix(trimmed, []byte(".")) {
			trimmed = trimmed[1:]
		}
		if tooBig {
			continue // keep reading until the end of the answer
		}
		if max > 0 && int64(buf.Len()+len(trimmed)+2) > max {
			tooBig = true
			buf.Reset()
			continue
		}
		buf.Write(trimmed)
		buf.WriteString("\r\n")
	}
	if tooBig {
		return nil, errPOP3TooBig
	}
	return buf.Bytes(), nil
}

// list returns every message with its UID and size (UIDL + LIST).
func (p *pop3Conn) list() ([]pop3Message, error) {
	if _, err := p.cmd("UIDL"); err != nil {
		return nil, fmt.Errorf("the server does not support UIDL: %w", err)
	}
	raw, err := p.readMulti(32 * 1024 * 1024)
	if err != nil {
		return nil, err
	}
	byNum := map[int]*pop3Message{}
	messages := []pop3Message{}
	for _, line := range strings.Split(string(raw), "\r\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		num, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		messages = append(messages, pop3Message{Num: num, UID: fields[1]})
	}
	for i := range messages {
		byNum[messages[i].Num] = &messages[i]
	}

	if _, err := p.cmd("LIST"); err != nil {
		return nil, err
	}
	raw, err = p.readMulti(32 * 1024 * 1024)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(raw), "\r\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		num, err1 := strconv.Atoi(fields[0])
		size, err2 := strconv.ParseInt(fields[1], 10, 64)
		if err1 == nil && err2 == nil && byNum[num] != nil {
			byNum[num].Size = size
		}
	}
	return messages, nil
}

// top returns the headers of a message (TOP n 0).
func (p *pop3Conn) top(num int) ([]byte, error) {
	if _, err := p.cmd(fmt.Sprintf("TOP %d 0", num)); err != nil {
		return nil, err
	}
	return p.readMulti(1024 * 1024)
}

// retr downloads a whole message (up to max bytes).
func (p *pop3Conn) retr(num int, max int64) ([]byte, error) {
	if _, err := p.cmd(fmt.Sprintf("RETR %d", num)); err != nil {
		return nil, err
	}
	return p.readMulti(max)
}

// count returns the number of messages (STAT), for the connection test.
func (p *pop3Conn) count() (int, error) {
	line, err := p.cmd("STAT")
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return 0, nil
	}
	n, _ := strconv.Atoi(fields[0])
	return n, nil
}
