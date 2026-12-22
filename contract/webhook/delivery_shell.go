//purity:shell

package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
)

func DeliverySignature(key []byte, id, receivedAt string, body []byte) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(id))
	m.Write([]byte("\n"))
	m.Write([]byte(receivedAt))
	m.Write([]byte("\n"))
	m.Write(body)
	return "v1=" + hex.EncodeToString(m.Sum(nil))
}

func VerifyDelivery(key []byte, h http.Header, body []byte) string {
	expected := DeliverySignature(key, h.Get("X-Whisk-Webhook-Id"), h.Get("X-Whisk-Webhook-Received-At"), body)
	return deliveryReason(key, h, expected)
}
