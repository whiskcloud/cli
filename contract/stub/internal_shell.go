//purity:shell

package stub

import (
	"bytes"
	"io"
	"net/http"
	"time"
)

func (i *internal) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	s := i.stub
	stripIdentityHeaders(r.Header, ownDelivery(r.Header.Get(stubDeliveryMarker), s.deliveryMarker))
	i.jobHeaders(r)
	reqID := newULID()
	r.Header.Set("X-Whisk-Request-Id", reqID)
	w.Header().Set("X-Whisk-Request-Id", reqID)
	r.Header.Set("X-Whisk-Audience", "service")
	r.Header.Set("X-Whisk-Org", s.orgID)
	caller := internalCaller(r.Header.Get("Authorization"), s.serviceToken)
	switch caller {
	case callerInvalid:
		writeError(w, r, http.StatusUnauthorized, authRequired("The service token is not valid.", "Send Authorization: Bearer $WHISK_SERVICE_TOKEN, read from the environment at request time."))
		return
	case callerApp:
		r.Header.Set("X-Whisk-Service-App", s.appID)
		r.Header.Del("Authorization")
	}
	rec := &statusRecorder{ResponseWriter: w, status: 200}
	i.proxy.ServeHTTP(rec, r)
	s.logf("internal %s %s -> %d (service, %s) %s", r.Method, r.URL.Path, rec.status, callerLabel(caller, s.manifest.Name), time.Since(start).Round(time.Millisecond))
}

func (i *internal) jobHeaders(r *http.Request) {
	job := isJobRequest(r.Method, r.URL.Path, i.stub.manifest.Queue.Endpoint)
	if !job {
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	for _, kv := range jobHeaderPairs(body) {
		r.Header.Set(kv[0], kv[1])
	}
}

func stripIdentityHeaders(h http.Header, ownDelivery bool) {
	h.Del(stubDeliveryMarker)
	for _, name := range foreignIdentity(h, ownDelivery) {
		h.Del(name)
	}
}
