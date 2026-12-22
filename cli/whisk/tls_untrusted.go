package whisk

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"strings"

	"github.com/samber/lo"
	"github.com/whisk-run/cli/internal/output"
)

type trustedFiles struct {
	words   string
	details map[string]any
}

func trustOf(file, dir string) trustedFiles {
	switch {
	case file != "" && dir != "":
		return trustedFiles{"only the certificates in SSL_CERT_FILE=" + file + " and SSL_CERT_DIR=" + dir, map[string]any{"ssl_cert_file": file, "ssl_cert_dir": dir}}
	case file != "":
		return trustedFiles{"only the certificates in SSL_CERT_FILE=" + file, map[string]any{"ssl_cert_file": file}}
	case dir != "":
		return trustedFiles{"only the certificates in SSL_CERT_DIR=" + dir, map[string]any{"ssl_cert_dir": dir}}
	}
	return trustedFiles{}
}

func untrustedTLS(cause, goos, file, dir string) *output.Error {
	trust := trustOf(file, dir)
	details := func(trusts string) map[string]any {
		return lo.Assign(map[string]any{"cause": cause}, trust.details, map[string]any{"trusts": trusts})
	}
	switch {
	case trust.words != "" && platformStore(goos):
		return output.New("TLS_UNTRUSTED", "whisk does not trust the platform's certificate. It is trusting the "+systemStore(goos)+" and "+strings.TrimPrefix(trust.words, "only ")+".",
			"Neither holds the root that signed it. Something on this machine or network, usually an HTTPS-inspecting proxy or antivirus, is re-signing traffic: add its current root to the "+systemStore(goos)+", then run the command again.", details("system+env"))
	case trust.words != "":
		return output.New("TLS_UNTRUSTED", "whisk does not trust the platform's certificate. It is trusting "+trust.words+".",
			"Unset the variable so whisk uses the "+systemStore(goos)+", or update the file with the current root certificate. A root that changed is usually an HTTPS-inspecting proxy or antivirus that re-signs traffic and has rotated its certificate. Then run the command again.", details("env"))
	}
	return output.New("TLS_UNTRUSTED", "whisk does not trust the platform's certificate. It is trusting the "+systemStore(goos)+".",
		"Something on this machine or network, usually an HTTPS-inspecting proxy or antivirus, is re-signing traffic with a root the "+systemStore(goos)+" does not hold. Add that root to the store (or point SSL_CERT_FILE at a bundle that includes it), then run the command again.", details("system"))
}

func systemStore(goos string) string {
	switch goos {
	case "windows":
		return "Windows certificate store"
	case "darwin":
		return "macOS keychain"
	default:
		return "system's CA certificates"
	}
}

func tlsMessage(msg string) bool {
	return strings.Contains(msg, "x509: ") || strings.Contains(msg, "tls: failed to verify certificate")
}

func apiTLSUntrusted(err error, goos string, getenv func(string) string) *output.Error {
	untrusted := isTLSUntrusted(err)
	if !untrusted {
		return nil
	}
	return untrustedTLS(err.Error(), goos, getenv("SSL_CERT_FILE"), getenv("SSL_CERT_DIR"))
}

func isTLSUntrusted(err error) bool {
	if err == nil {
		return false
	}
	return certificateError(err) || tlsMessage(err.Error())
}

func certificateError(err error) bool {
	var (
		unknown  x509.UnknownAuthorityError
		invalid  x509.CertificateInvalidError
		hostname x509.HostnameError
		verify   *tls.CertificateVerificationError
	)
	return errors.As(err, &unknown) || errors.As(err, &invalid) || errors.As(err, &hostname) || errors.As(err, &verify)
}
