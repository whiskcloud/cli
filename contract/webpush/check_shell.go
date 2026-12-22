//purity:shell

package webpush

import (
	"crypto/ecdh"
	"net/url"

	"github.com/whisk-run/contract/apitypes"
)

func CheckSend(in apitypes.SendPushRequest) (Send, *Problem) {
	return checkSend(in, openLink(in.URL), openLink(in.Icon))
}

func openLink(raw string) link {
	u, err := url.Parse(raw)
	return link{raw: raw, u: u, err: err}
}

func Service(endpoint string) (string, bool) {
	return service(url.Parse(endpoint))
}

func CheckSubscription(endpoint, p256dh, auth string) (Subscription, *Problem) {
	_, served := Service(endpoint)
	pub, pubErr := unb64(p256dh)
	_, keyErr := ecdh.P256().NewPublicKey(pub)
	secret, authErr := unb64(auth)
	return checkSubscription(offered{endpoint: endpoint, p256dh: p256dh, auth: auth, served: served,
		pub: pub, pubErr: pubErr, keyErr: keyErr, secret: secret, authErr: authErr})
}
