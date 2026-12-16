package blinvoicereceived

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Protocols and security of a mailbox.
const (
	ProtocolIMAP = "IMAP"
	ProtocolPOP3 = "POP3"

	SecuritySSL      = "SSL"      // TLS from the start (IMAP 993, POP3 995)
	SecurityStartTLS = "STARTTLS" // plain connection upgraded to TLS (IMAP 143, POP3 110)
	SecurityNone     = "NONE"     // no TLS: only with INVSYS_MAILBOX_ALLOW_INSECURE=true (local tests)
)

const (
	dialTimeout    = 15 * time.Second
	commandTimeout = 60 * time.Second
	checkTimeout   = 5 * time.Minute
)

// defaultPort returns the usual port of a protocol + security.
func defaultPort(protocol, security string) int {
	switch {
	case protocol == ProtocolPOP3 && security == SecuritySSL:
		return 995
	case protocol == ProtocolPOP3:
		return 110
	case security == SecuritySSL:
		return 993
	default:
		return 143
	}
}

// errPrivateAddress: the server is on a private / local network.
var errPrivateAddress = errors.New("the mail server address is on a private or local network")

// safeDialer returns a dialer that refuses private, loopback and link-local
// addresses (a mailbox setting must never reach the internal network of the
// invsys server), unless allowPrivate (local tests). The check runs on the IP
// actually used, so a DNS trick can not avoid it.
func safeDialer(allowPrivate bool) *net.Dialer {
	return &net.Dialer{
		Timeout: dialTimeout,
		Control: func(network, address string, _ syscall.RawConn) error {
			if allowPrivate {
				return nil
			}
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || isPrivateIP(ip) {
				return errPrivateAddress
			}
			return nil
		},
	}
}

func isPrivateIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() ||
		ip.Equal(net.IPv4bcast) || (ip.To4() != nil && ip.To4()[0] == 100 && ip.To4()[1]&0xC0 == 64) // 100.64.0.0/10
}

func tlsConfig(host string) *tls.Config {
	return &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
}

func address(host string, port int) string {
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// friendlyError turns a connection error into a short message for the screen
// (never the password).
func friendlyError(err error) string {
	if err == nil {
		return ""
	}
	message := err.Error()
	lower := strings.ToLower(message)
	var dnsErr *net.DNSError
	switch {
	case errors.Is(err, errPrivateAddress) || strings.Contains(lower, errPrivateAddress.Error()):
		return "The mail server address is on a private or local network; use the public address of your mail server."
	case errors.As(err, &dnsErr):
		return "The mail server name was not found; check the server."
	case strings.Contains(lower, "connection refused"):
		return "The mail server refused the connection; check the server and the port."
	case strings.Contains(lower, "i/o timeout"), strings.Contains(lower, "deadline exceeded"):
		return "The mail server did not answer in time; check the server, the port and the security."
	case strings.Contains(lower, "certificate"), strings.Contains(lower, "x509"):
		return "The certificate of the mail server is not valid for that name."
	case strings.Contains(lower, "tls"), strings.Contains(lower, "first record does not look like"):
		return "The security (SSL / STARTTLS) does not match the server and port."
	case strings.Contains(lower, "authenticat"), strings.Contains(lower, "login"), strings.Contains(lower, "password"),
		strings.Contains(lower, "credentials"), strings.Contains(lower, "-err"):
		return "The mail server did not accept the user or the password. Gmail needs an app password; Outlook / Microsoft 365 do not accept passwords (use the AlephK mailbox with a forward)."
	case strings.Contains(lower, "mailbox") && strings.Contains(lower, "exist"), strings.Contains(lower, "no such"):
		return "The folder does not exist in this mailbox."
	}
	if len(message) > 200 {
		message = message[:200]
	}
	return fmt.Sprintf("The mailbox could not be read: %s", message)
}
