package platformpage

import (
	"html"
	"slices"
	"strconv"
	"strings"
)

type Page struct {
	Heading   string
	App       string
	Lines     []string
	Code      string
	RequestID string
	Waiting   bool
	Offer     *Offer
	Account   *Account
	Script    string
	NoScript  string
	Retry     *Retry
	Plain     bool
}

type Retry struct {
	After    int
	AfterJS  string
	Hidden   bool
	Sentence string
}

const (
	ReloadFlag      = "__whisk_reload"
	PlainReloadFlag = "__reload"
)

func healScript(flag string) string {
	return `var whiskKey='whisk_reload:'+location.pathname+location.search;` +
		`function whiskMay(){` +
		`if(/[?&]` + flag + `=1(&|$)/.test(location.search))return '';` +
		`try{var s=window.sessionStorage,t=Number(s.getItem(whiskKey))||0;` +
		`if(Date.now()-t<300000)return '';` +
		`s.setItem(whiskKey,String(Date.now()));if(s.getItem(whiskKey))return 'reload';}catch(e){}` +
		`return 'flag';}` +
		`function whiskGiveUp(){var s=document.querySelector('.spin');if(s)s.style.display='none';` +
		`var r=document.getElementById('whisk-retry');if(r)r.hidden=false;}` +
		`function whiskHeal(after){var how=whiskMay();if(!how){whiskGiveUp();return;}` +
		`setTimeout(function(){if(how==='reload'){location.reload();return;}` +
		`var u=location.href.replace(/#.*$/,'');` +
		`location.replace(u+(u.indexOf('?')<0?'?':'&')+'` + flag + `=1');},after*1000);}`
}

func (p Page) script() string {
	if p.Retry == nil {
		return p.Script
	}
	return healScript(reloadFlag(p.Plain)) + healCall(*p.Retry) + p.Script
}

func reloadFlag(plain bool) string {
	if plain {
		return PlainReloadFlag
	}
	return ReloadFlag
}

func healCall(r Retry) string {
	switch {
	case r.AfterJS != "":
		return `whiskHeal(Math.min(Math.max(parseInt(` + r.AfterJS + `,10)||5,1),120));`
	case r.After > 0:
		return `whiskHeal(` + strconv.Itoa(r.After) + `);`
	}
	return ""
}

type Account struct {
	Email     string
	SwitchURL string
}

type Offer struct {
	Link string
	URL  string
	Rest string
}

const style = `:root{color-scheme:light}*{box-sizing:border-box}` +
	`body{margin:0;min-height:100vh;display:flex;flex-direction:column;background:#faf8f3;color:#14213d;` +
	`font:16px/1.5 ui-sans-serif,system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}` +
	`header,footer{padding:1.25rem 1.5rem}` +
	`.mark{display:inline-flex;align-items:center;gap:.45rem;color:#14213d;text-decoration:none;` +
	`font-family:Georgia,"Times New Roman",serif;font-size:1.3rem;letter-spacing:-.01em}` +
	`.dot{width:.6rem;height:.6rem;border-radius:50%;background:#e3a92b;display:inline-block}` +
	`main{flex:1;display:flex;align-items:center;justify-content:center;padding:1.5rem}` +
	`.card{width:100%;max-width:34rem;background:#fff;border:1px solid #e6e1d3;border-radius:10px;padding:2rem}` +
	`.kicker{margin:0 0 .5rem;font:500 .75rem/1.4 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;` +
	`letter-spacing:.08em;text-transform:uppercase;color:#8a5a00}` +
	`h1{margin:0 0 .75rem;font:400 1.75rem/1.2 Georgia,"Times New Roman",serif;letter-spacing:-.01em}` +
	`p{margin:.5rem 0;color:#4c5670}` +
	`.small{margin-top:1.25rem;padding-top:1rem;border-top:1px solid #e6e1d3;font-size:.8rem}` +
	`.offer{margin:1.25rem 0 0;padding:.75rem 1rem;background:#fdf6e3;` +
	`border-radius:6px;color:#14213d;font-size:.95rem}.offer a{color:#8a5a00;font-weight:600}` +
	`code{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:.9em;color:#14213d}` +
	`.account{margin-top:1.25rem;color:#14213d}.account a{color:#8a5a00;font-weight:600}` +
	`.spin{width:2rem;height:2rem;margin:0 0 1.25rem;border:3px solid #f3e2b0;border-top-color:#e3a92b;` +
	`border-radius:50%;animation:s 1s linear infinite}@keyframes s{to{transform:rotate(360deg)}}` +
	`@media (prefers-reduced-motion:reduce){.spin{animation-duration:3s}}` +
	`footer{background:#14213d;color:#fff;font-size:.85rem}footer .mark{color:#fff;font-size:1.05rem}` +
	`.retry a{display:inline-block;min-height:2.75rem;margin-top:.5rem;padding:.6rem 1.25rem;` +
	`background:#14213d;color:#fff;border-radius:6px;text-decoration:none;font-weight:600}` +
	`.retry a:focus-visible{outline:3px solid #e3a92b;outline-offset:2px}` +
	`@media (max-width:480px){.card{padding:1.5rem}h1{font-size:1.5rem}}`

const plainStyle = `:root{color-scheme:light}*{box-sizing:border-box}` +
	`body{margin:0;min-height:100vh;display:flex;flex-direction:column;background:#f5f6f8;color:#1f2328;` +
	`font:16px/1.5 ui-sans-serif,system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}` +
	`header{padding:1.25rem 1.5rem}` +
	`.name{font-weight:600;font-size:1.05rem;color:#1f2328}` +
	`main{flex:1;display:flex;align-items:center;justify-content:center;padding:1.5rem}` +
	`.card{width:100%;max-width:34rem;background:#fff;border:1px solid #d8dee4;border-radius:10px;padding:2rem}` +
	`h1{margin:0 0 .75rem;font:600 1.5rem/1.25 ui-sans-serif,system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}` +
	`p{margin:.5rem 0;color:#57606a}` +
	`.small{margin-top:1.25rem;padding-top:1rem;border-top:1px solid #d8dee4;font-size:.8rem}` +
	`code{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:.9em;color:#1f2328}` +
	`.account{margin-top:1.25rem;color:#1f2328}.account a{color:#1f2328;font-weight:600}` +
	`.spin{width:2rem;height:2rem;margin:0 0 1.25rem;border:3px solid #d8dee4;border-top-color:#57606a;` +
	`border-radius:50%;animation:s 1s linear infinite}@keyframes s{to{transform:rotate(360deg)}}` +
	`@media (prefers-reduced-motion:reduce){.spin{animation-duration:3s}}` +
	`.retry a{display:inline-block;min-height:2.75rem;margin-top:.5rem;padding:.6rem 1.25rem;` +
	`background:#1f2328;color:#fff;border-radius:6px;text-decoration:none;font-weight:600}` +
	`.retry a:focus-visible{outline:3px solid #57606a;outline-offset:2px}` +
	`@media (max-width:480px){.card{padding:1.5rem}h1{font-size:1.35rem}}`

func Render(p Page) string {
	return strings.Join([]string{
		`<!doctype html><html lang="en"><head><meta charset="utf-8">`,
		`<meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex">`,
		`<title>` + html.EscapeString(pageTitle(p)) + `</title><style>` + pageStyle(p.Plain) + `</style></head><body>`,
		pageHeader(p),
		`<main><div class="card">`,
		when(p.Waiting, `<div class="spin" role="presentation"></div>`),
		when(p.App != "" && !p.Plain, `<p class="kicker">`+html.EscapeString(p.App)+`</p>`),
		`<h1>` + html.EscapeString(p.Heading) + `</h1>`,
		strings.Join(slices.Collect(func(yield func(string) bool) {
			for _, l := range p.Lines {
				if l != "" && !yield(`<p>`+html.EscapeString(l)+`</p>`) {
					return
				}
			}
		}), ""),
		offerLine(p.Offer),
		accountLine(p.Account),
		retryLine(p.Retry),
		when(p.NoScript != "", `<noscript><p>`+html.EscapeString(p.NoScript)+`</p></noscript>`),
		smallLine(smallPrint(p)),
		`</div></main>`,
		when(!p.Plain, `<footer>`+html.EscapeString(hosted(p.App))+`</footer>`),
		scriptLine(p.script()),
		`</body></html>` + "\n",
	}, "")
}

func when(show bool, s string) string {
	if show {
		return s
	}
	return ""
}

func pageTitle(p Page) string {
	if p.App != "" {
		return p.Heading + " · " + p.App
	}
	return p.Heading
}

func pageStyle(plain bool) string {
	if plain {
		return plainStyle
	}
	return style
}

func pageHeader(p Page) string {
	switch {
	case !p.Plain:
		return `<header><span class="mark"><span class="dot" aria-hidden="true"></span>whisk</span></header>`
	case p.App != "":
		return `<header><span class="name">` + html.EscapeString(p.App) + `</span></header>`
	}
	return ""
}

func offerLine(o *Offer) string {
	if o == nil || o.Link == "" || !strings.HasPrefix(o.URL, "https://") {
		return ""
	}
	return `<p class="offer"><a href="` + html.EscapeString(o.URL) + `">` + html.EscapeString(o.Link) + `</a>` +
		when(o.Rest != "", ` `+html.EscapeString(o.Rest)) + `</p>`
}

func accountLine(a *Account) string {
	if a == nil || a.Email == "" {
		return ""
	}
	return `<p class="account">Signed in as <strong>` + html.EscapeString(a.Email) + `</strong>` +
		when(strings.HasPrefix(a.SwitchURL, "https://"), ` · <a href="`+html.EscapeString(a.SwitchURL)+`">Switch account</a>`) +
		`</p>`
}

func retryLine(r *Retry) string {
	if r == nil {
		return ""
	}
	return `<p class="retry" id="whisk-retry"` + when(r.Hidden, ` hidden`) + `>` +
		when(r.Sentence != "", html.EscapeString(r.Sentence)+`<br>`) + `<a href="">Retry</a></p>`
}

func smallLine(small string) string {
	return when(small != "", `<p class="small">`+small+`</p>`)
}

func scriptLine(js string) string {
	return when(js != "", `<script>`+js+`</script>`)
}

func smallPrint(p Page) string {
	return strings.Join(slices.Concat(
		whenAll(p.Code != "", `<code>`+html.EscapeString(p.Code)+`</code>`),
		whenAll(p.RequestID != "", `request <code>`+html.EscapeString(p.RequestID)+`</code>`),
	), " · ")
}

func whenAll(show bool, s string) []string {
	if show {
		return []string{s}
	}
	return nil
}

func PlainLines(message string, status int) []string {
	return slices.Concat(
		whenAll(message != "" && !strings.Contains(strings.ToLower(message), "whisk"), message),
		[]string{plainNext(status)},
	)
}

func plainNext(status int) string {
	switch {
	case status >= 500:
		return "Try again in a moment."
	case status == 401:
		return "Open the app again to sign in."
	case status == 403:
		return "If you think you should have access, ask whoever gave you this address."
	case status == 429:
		return "Wait a moment, then try again."
	}
	return "Go back and try again."
}

func hosted(app string) string {
	if app == "" {
		return "Whisk hosts business apps built with AI."
	}
	return app + " is hosted on Whisk."
}
