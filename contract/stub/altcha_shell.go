//purity:shell

package stub

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strconv"
	"time"
)

func (a altcha) newChallenge(now time.Time) altchaChallenge {
	number := int(now.UnixNano()>>8) % a.maxNumber
	salt := randomToken(12) + "?expires=" + strconv.FormatInt(now.Add(10*time.Minute).Unix(), 10)
	challenge := sha256Hex(salt + strconv.Itoa(number))
	return altchaChallenge{Algorithm: "SHA-256", Challenge: challenge, Salt: salt, Signature: a.sign(challenge), MaxNumber: a.maxNumber}
}

func (a altcha) verify(payload string, now time.Time) bool {
	s, readable := solutionOf(payload)
	if !readable {
		return false
	}
	query, err := url.ParseQuery(afterQuestion(s.Salt))
	lapsed := expired(query, err, now)
	if lapsed {
		return false
	}
	return solves(s, a.sign(s.Challenge))
}

func (a altcha) sign(challenge string) string {
	m := hmac.New(sha256.New, a.key)
	m.Write([]byte(challenge))
	return hex.EncodeToString(m.Sum(nil))
}
