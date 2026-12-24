//purity:shell

package stub

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"time"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/webpush"
)

func newPushStore() *pushStore {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	return &pushStore{key: publicKey(k, err), devices: []keptDevice{}}
}

func (a *api) push(w http.ResponseWriter, r *http.Request, rest string) {
	authed := a.bearerOK(r)
	if !authed {
		writeError(w, r, 401, authRequired("The push endpoints need the service token.", "Send Authorization: Bearer $WHISK_SERVICE_TOKEN."))
		return
	}
	ps := a.stub.push
	step := pushAction(rest, r.Method)
	switch step.action {
	case "add", "list", "remove":
		ps.devicesRoute(w, r, step.action)
	case "send", "sent", "status":
		ps.sendsRoute(w, r, step.action, step.id)
	default:
		writeError(w, r, 404, pushUnknownRouteBody())
	}
}

func (ps *pushStore) devicesRoute(w http.ResponseWriter, r *http.Request, action string) {
	switch action {
	case "add":
		ps.addDevice(w, r)
	case "list":
		writeJSON(w, 200, apitypes.List[apitypes.PushDevice]{Items: ps.list(r.URL.Query().Get("user"))})
	default:
		ps.removeDevices(w, r)
	}
}

func (ps *pushStore) sendsRoute(w http.ResponseWriter, r *http.Request, action, id string) {
	switch action {
	case "send":
		ps.send(w, r)
	case "sent":
		writeJSON(w, 200, map[string]any{"notifications": ps.sent()})
	default:
		ps.status(w, r, id)
	}
}

func (ps *pushStore) addDevice(w http.ResponseWriter, r *http.Request) {
	var in apitypes.AddPushDeviceRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	if err := dec.Decode(&in); err != nil {
		writeError(w, r, 400, pushBodyInvalid("Send {user, subscription, label}."))
		return
	}
	userProblem := webpush.CheckUser(in.User)
	if userProblem != nil {
		writeError(w, r, 400, pushProblemBody(userProblem))
		return
	}
	sub, problem := webpush.CheckSubscription(in.Subscription.Endpoint, in.Subscription.Keys.P256DH, in.Subscription.Keys.Auth)
	if problem != nil {
		writeError(w, r, 400, pushProblemBody(problem))
		return
	}
	service, _ := webpush.Service(sub.Endpoint)
	writeJSON(w, 201, ps.keep(in, sub.Endpoint, service, newULID(), time.Now().UTC()))
}

func (ps *pushStore) keep(in apitypes.AddPushDeviceRequest, endpoint, service, id string, at time.Time) apitypes.PushDevice {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	next, device := deviceUpserted(ps.devices, in, endpoint, service, id, at)
	ps.devices = next
	return device
}

func (ps *pushStore) list(user string) []apitypes.PushDevice {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return devicesOf(ps.devices, user)
}

func (ps *pushStore) removeDevices(w http.ResponseWriter, r *http.Request) {
	user, endpoint := r.URL.Query().Get("user"), r.URL.Query().Get("endpoint")
	unnamed := removeProblem(user, endpoint)
	if unnamed != nil {
		writeError(w, r, 400, *unnamed)
		return
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	kept, removed := devicesWithout(ps.devices, user, endpoint)
	ps.devices = kept
	writeJSON(w, 200, apitypes.PushDevicesRemoved{Removed: removed})
}

func (ps *pushStore) send(w http.ResponseWriter, r *http.Request) {
	var in apitypes.SendPushRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	if err := dec.Decode(&in); err != nil {
		writeError(w, r, 400, pushBodyInvalid("Send {to, title, body, url}."))
		return
	}
	send, problem := webpush.CheckSend(in)
	if problem != nil {
		writeError(w, r, 400, pushProblemBody(problem))
		return
	}
	at := time.Now().UTC()
	ps.mu.Lock()
	defer ps.mu.Unlock()
	k := keptPushOf(newULID(), send, deliveriesFor(ps.devices, send.Users, at), at)
	ps.sends = lastSends(ps.sends, k)
	writeJSON(w, 202, k.PushSent)
}

func (ps *pushStore) sent() []keptPush {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return newestFirst(ps.sends)
}

func (ps *pushStore) status(w http.ResponseWriter, r *http.Request, id string) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	answer, missing := pushSendAnswer(ps.sends, id)
	if missing != nil {
		writeError(w, r, 404, *missing)
		return
	}
	writeJSON(w, 200, answer)
}

func (e *edge) servePush(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	keyed := path == webpush.KeyPath
	if keyed {
		writeJSON(w, 200, map[string]string{"key": e.stub.push.key})
		return
	}
	file := pushFileAt(path, e.stub.manifest)
	for _, kv := range file.headers {
		w.Header().Set(kv[0], kv[1])
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(file.body)
}

func publicKey(k *ecdh.PrivateKey, err error) string {
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes())
}
