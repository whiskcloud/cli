package stub

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type altcha struct {
	key       []byte
	maxNumber int
}

type altchaChallenge struct {
	Algorithm string `json:"algorithm"`
	Challenge string `json:"challenge"`
	Salt      string `json:"salt"`
	Signature string `json:"signature"`
	MaxNumber int    `json:"maxnumber"`
}

type altchaSolution struct {
	Algorithm string `json:"algorithm"`
	Challenge string `json:"challenge"`
	Number    int    `json:"number"`
	Salt      string `json:"salt"`
	Signature string `json:"signature"`
}

func solve(c altchaChallenge) (altchaSolution, bool) {
	for n := range c.MaxNumber + 1 {
		if sha256Hex(c.Salt+strconv.Itoa(n)) == c.Challenge {
			return altchaSolution{Algorithm: c.Algorithm, Challenge: c.Challenge, Number: n, Salt: c.Salt, Signature: c.Signature}, true
		}
	}
	return altchaSolution{}, false
}

func solutionOf(payload string) (altchaSolution, bool) {
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return altchaSolution{}, false
	}
	var s altchaSolution
	if err := json.Unmarshal(raw, &s); err != nil || s.Algorithm != "SHA-256" {
		return altchaSolution{}, false
	}
	return s, true
}

func expired(query url.Values, parseErr error, now time.Time) bool {
	if parseErr != nil {
		return false
	}
	exp, err := strconv.ParseInt(query.Get("expires"), 10, 64)
	return err == nil && now.Unix() > exp
}

func solves(s altchaSolution, signature string) bool {
	return hmac.Equal([]byte(signature), []byte(s.Signature)) && sha256Hex(s.Salt+strconv.Itoa(s.Number)) == s.Challenge
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func afterQuestion(s string) string {
	_, after, _ := strings.Cut(s, "?")
	return after
}

func encodeSolution(s altchaSolution) string {
	b, _ := json.Marshal(s)
	return base64.StdEncoding.EncodeToString(b)
}

func challengeFor(token string, now time.Time, maxNumber int) altchaChallenge {
	number := int(now.UnixNano()>>8) % maxNumber
	salt := token + "?expires=" + strconv.FormatInt(now.Add(10*time.Minute).Unix(), 10)
	return altchaChallenge{Algorithm: "SHA-256", Challenge: sha256Hex(salt + strconv.Itoa(number)), Salt: salt, MaxNumber: maxNumber}
}

func liveSolution(payload string, now time.Time) (altchaSolution, bool) {
	s, ok := solutionOf(payload)
	query, err := url.ParseQuery(afterQuestion(s.Salt))
	if !ok || expired(query, err, now) {
		return altchaSolution{}, false
	}
	return s, true
}
