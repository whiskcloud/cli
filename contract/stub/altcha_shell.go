//purity:shell

package stub

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"time"
)

func (a altcha) newChallenge(now time.Time) altchaChallenge {
	c := challengeFor(randomToken(12), now, a.maxNumber)
	c.Signature = a.sign(c.Challenge)
	return c
}

func (a altcha) verify(payload string, now time.Time) bool {
	s, ok := liveSolution(payload, now)
	if !ok {
		return false
	}
	return solves(s, a.sign(s.Challenge))
}

func (a altcha) sign(challenge string) string {
	m := hmac.New(sha256.New, a.key)
	m.Write([]byte(challenge))
	return hex.EncodeToString(m.Sum(nil))
}
