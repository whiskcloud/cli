package stub

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/routes"
	"github.com/whisk-run/contract/webpush"
)

const (
	routeLogin     = "login"
	routeLogout    = "logout"
	routeReady     = "ready"
	routeMedia     = "media"
	routeService   = "service"
	routeApp       = "app"
	routePush      = "push"
	routeAmbiguous = "ambiguous"
)

func entryRoute(escaped, path string, service bool) string {
	switch {
	case routes.Ambiguous(escaped):
		return routeAmbiguous
	case pushPath(path):
		return routePush
	}
	return edgeRoute(path, service)
}

func pushPath(path string) bool {
	return slices.Contains([]string{webpush.PagePath, webpush.WorkerPath, webpush.KeyPath, webpush.InstallPath}, path)
}

func routeRefusal(route, path string) (int, werrors.Body) {
	if route == routeAmbiguous {
		return http.StatusBadRequest, pathAmbiguousBody()
	}
	return http.StatusUnauthorized, serviceRouteBody(path)
}

type refusal struct {
	status       int
	location     string
	authenticate string
	body         werrors.Body
}

func signInHeaders(to refusal) [][2]string {
	if to.authenticate == "" {
		return nil
	}
	return [][2]string{{"WWW-Authenticate", to.authenticate}}
}

func accessRefusal(action, method, path, host, requestURI, site string) *refusal {
	switch action {
	case actionLogin:
		return &refusal{location: loginRedirect(requestURI)}
	case actionDeny:
		return &refusal{status: http.StatusUnauthorized, authenticate: wwwAuthenticate(host), body: signInRequiredBody(path)}
	case actionCSRF:
		return &refusal{status: http.StatusForbidden, body: csrfBody(method, path, site)}
	}
	return nil
}

func edgeRoute(path string, service bool) string {
	switch {
	case path == "/.whisk/login":
		return routeLogin
	case path == "/.whisk/logout":
		return routeLogout
	case path == "/.whisk/ready":
		return routeReady
	case mediaPath(path):
		return routeMedia
	case service:
		return routeService
	}
	return routeApp
}

const (
	actionProxy = "proxy"
	actionLogin = "login"
	actionDeny  = "deny"
	actionCSRF  = "csrf"
)

type accessIn struct {
	SignedIn, Public, Navigation, Mutating, AppCookies, CSRFExempt, HasAuthorization, SameOrigin bool
	Identity                                                                                     identity
	Org, Session                                                                                 string
}

type accessOut struct {
	Action   string
	Audience string
	Headers  [][2]string
}

func edgeAccess(in accessIn) accessOut {
	switch {
	case in.SignedIn:
	case in.Public:
	case in.Navigation:
		return accessOut{Action: actionLogin, Audience: "anonymous"}
	default:
		return accessOut{Action: actionDeny, Audience: "anonymous"}
	}
	crossSite := (in.SignedIn || in.AppCookies) && in.Mutating && !in.CSRFExempt && !in.HasAuthorization && !in.SameOrigin
	if crossSite {
		return accessOut{Action: actionCSRF, Audience: audienceOf(in)}
	}
	return accessOut{Action: actionProxy, Audience: audienceOf(in), Headers: accessHeaders(in)}
}

func audienceOf(in accessIn) string {
	if in.SignedIn {
		return in.Identity.Audience
	}
	return "anonymous"
}

func accessHeaders(in accessIn) [][2]string {
	if !in.SignedIn {
		return [][2]string{{"X-Whisk-Audience", "anonymous"}}
	}
	return identityHeaders(in.Identity, in.Org, in.Session)
}

func identityHeaders(id identity, org, session string) [][2]string {
	base := [][2]string{
		{"X-Whisk-Audience", id.Audience},
		{"X-Whisk-User-Id", id.UserID},
		{"X-Whisk-Email", id.Email},
		{"X-Whisk-Name", id.Name},
		{"X-Whisk-Org", org},
		{"X-Whisk-Session-Id", session},
	}
	if id.Audience != "team" {
		return base
	}
	return slices.Concat(base, groupHeaders(id.Groups), [][2]string{{"X-Whisk-Roles", strings.Join(id.Roles, ",")}})
}

func groupHeaders(groups []string) [][2]string {
	if len(groups) == 0 {
		return [][2]string{}
	}
	return [][2]string{{"X-Whisk-Groups", strings.Join(groups, ",")}}
}

func identityOf(id *identity) identity {
	if id == nil {
		return identity{}
	}
	return *id
}

func flagHeaders(flags []string) [][2]string {
	if len(flags) == 0 {
		return [][2]string{}
	}
	return [][2]string{{"X-Whisk-Flags", strings.Join(flags, ",")}}
}

func dropForeignCookie(foreign, csrfExempt bool) bool { return foreign && !csrfExempt }

func wantsChallenge(method string, needed bool) bool { return method == http.MethodPost && needed }

func cacheHeaders(public bool) [][2]string {
	if public {
		return [][2]string{}
	}
	return [][2]string{{"Cache-Control", "private, no-store"}}
}

func pathAmbiguousBody() werrors.Body {
	return werrors.New("PATH_AMBIGUOUS", "The request path has a . or .. segment, so the app could serve a different route than the one it names.", "Send the path already resolved, as a browser does: /a/b/../c is /a/c.", nil)
}

func serviceRouteBody(path string) werrors.Body {
	return werrors.New("AUTH_REQUIRED", "This route only accepts platform deliveries.", "Function runs and webhook deliveries reach this route through the platform; nothing else needs to call it.", map[string]any{"route": path})
}

func signInRequiredBody(path string) werrors.Body {
	return werrors.New("AUTH_REQUIRED", "This route requires a signed-in user.", fmt.Sprintf("Navigate to /.whisk/login?return=%s to sign in, or add the route to routes.public in whisk.yaml if it is meant for everyone.", path), map[string]any{"route": path, "audience": "anonymous"})
}

func csrfBody(method, path, site string) werrors.Body {
	return werrors.New("CSRF_REJECTED", fmt.Sprintf("A %s to %s with cookies came from another site or another app.", method, path), fmt.Sprintf("Send the request from the app's own pages, or list %s under routes.csrf_off in whisk.yaml if a cross-site request is intended.", path), map[string]any{"route": path, "sec_fetch_site": site})
}

func challengeBody(path string, challenge altchaChallenge) werrors.Body {
	return werrors.New("CHALLENGE_REQUIRED", fmt.Sprintf("POST %s needs a solved challenge.", path), "Solve the challenge in details with the Altcha widget and resend with the payload in the altcha form field or the X-Altcha header.", map[string]any{"route": path, "challenge": challenge})
}

func wwwAuthenticate(host string) string { return fmt.Sprintf("Whisk realm=%q", host) }
