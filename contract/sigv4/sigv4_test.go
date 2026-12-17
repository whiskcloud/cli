package sigv4

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

func TestHMAC(t *testing.T) {
	for _, key := range []string{"", "k", "AWS4wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", strings.Repeat("x", 64), strings.Repeat("y", 200)} {
		m := hmac.New(sha256.New, []byte(key))
		m.Write([]byte("message"))
		if got, want := hex.EncodeToString(HMAC([]byte(key), "message")), hex.EncodeToString(m.Sum(nil)); got != want {
			t.Errorf("HMAC with a %d-byte key = %s, want %s", len(key), got, want)
		}
	}
}

func TestEscape(t *testing.T) {
	cases := []struct {
		in        string
		keepSlash bool
		want      string
	}{
		{"a b/c~d", true, "a%20b/c~d"},
		{"a b/c~d", false, "a%20b%2Fc~d"},
		{"ü+=", false, "%C3%BC%2B%3D"},
	}
	for _, c := range cases {
		if got := Escape(c.in, c.keepSlash); got != c.want {
			t.Errorf("Escape(%q, %v) = %q, want %q", c.in, c.keepSlash, got, c.want)
		}
	}
}

func TestPresignedMatchesAWS(t *testing.T) {
	amz := Stamp(time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC))
	q := Presigned("AKIAIOSFODNN7EXAMPLE", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", ScopeAt(amz, "us-east-1", "s3"), amz,
		24*time.Hour, "GET", "examplebucket.s3.amazonaws.com", "/test.txt", nil)
	if want := "X-Amz-Signature=aeeed9bbccd4d02ee5c0109b86d86835f995330da4c265957d157751f604d404"; !strings.HasSuffix(q, want) {
		t.Fatalf("Presigned = %s, want it to end %s", q, want)
	}
}

func TestAuthorizationMatchesAWS(t *testing.T) {
	amz := "20130524T000000Z"
	empty := Hash(nil)
	got := Authorization("AKIAIOSFODNN7EXAMPLE", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", ScopeAt(amz, "us-east-1", "s3"), amz, Request{
		Method: "GET", Path: "/test.txt",
		Headers: map[string]string{"host": "examplebucket.s3.amazonaws.com", "range": "bytes=0-9", "x-amz-content-sha256": empty, "x-amz-date": amz},
		Payload: empty,
	})
	if want := "Signature=f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41"; !strings.HasSuffix(got, want) {
		t.Fatalf("Authorization = %s, want it to end %s", got, want)
	}
}
