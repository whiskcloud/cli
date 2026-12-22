package webhook

import (
	"crypto/hmac"
	"net/http"
	"strings"
)

const DeliverySignatureHeader = "X-Whisk-Delivery-Signature"

func deliveryReason(key []byte, h http.Header, expected string) string {
	id, receivedAt, sig := h.Get("X-Whisk-Webhook-Id"), h.Get("X-Whisk-Webhook-Received-At"), h.Get(DeliverySignatureHeader)
	switch {
	case len(key) == 0:
		return "no_key"
	case h.Get("X-Whisk-Service-App") != "":
		return "service_app"
	case id == "" || receivedAt == "" || !strings.HasPrefix(sig, "v1="):
		return "missing"
	case !hmac.Equal([]byte(sig), []byte(expected)):
		return "mismatch"
	}
	return ""
}
