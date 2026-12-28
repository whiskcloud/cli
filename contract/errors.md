# Error catalogue

Every error the platform, the edge, the git hooks and the CLI produce has a stable code. The wire
format is the same everywhere:

```json
{
  "error": {
    "code": "SECRET_IN_COMMIT",
    "message": "A value that looks like a Stripe secret key is in src/config.ts line 12.",
    "fix": "Remove the value, declare STRIPE_SECRET_KEY under secrets in whisk.yaml, read it from the environment, and ask an owner to set it at https://whisk.run/o/acme/secrets.",
    "docs": "https://skill.whisk.run/errors/SECRET_IN_COMMIT",
    "details": { "file": "src/config.ts", "line": 12, "rule": "stripe-secret" }
  }
}
```

`code` is what an agent branches on. `message` says what happened, in one sentence, with the
specific names involved. `fix` says what to do next, in imperative sentences an agent can follow
without reading anything else. `docs` links to the section below. `details` is structured and
differs by code. Codes are upper snake case and never reused for a different meaning; new codes
are additive within a conventions version.

Each section states the HTTP status where one applies (`-` for codes that arrive in a deploy
record, a notification or CLI output rather than an HTTP response), when it occurs, the `fix`
text, and an example. `Surface` names where it comes from: `api`, `edge` (an app hostname),
`hooks` (the webhook ingress), `auth` (the sign-in host), `git` (pre-receive), `cli`, `deploy` (a deploy or build record),
`run` (a workflow run), `container` (whisk-init, in the app's own log), `node` (the node agent's answer
to the control plane, which lands in the deploy record).

Where a section says the platform's team, it means whoever runs the platform: Whisk on
whisk.run.

## AUTH_REQUIRED

Status: 401 · Surface: api, edge

When: no credential was presented. On the API, no bearer token or session. On an app hostname, a
private route was fetched without a session, or a service route (`queue.endpoint`, a webhook
handler) was requested from the internet.

Fix: For the API, run `whisk login` and retry. For an app route, sign in by navigating to
`/.whisk/login?return=<path>` on the app, or make the route public in `routes.public` if it is
meant for everyone.

```json
{"error":{"code":"AUTH_REQUIRED","message":"This route requires a signed-in user.","fix":"Navigate to /.whisk/login?return=/reports to sign in, or add the route to routes.public in whisk.yaml if it is meant for everyone.","docs":"https://skill.whisk.run/errors/AUTH_REQUIRED","details":{"route":"/reports","audience":"anonymous"}}}
```

## NATIVE_TOKEN_INVALID

Status: 401 · Surface: edge

When: a request to an app carried a phone or desktop app's access token (`Authorization: Bearer
whsk_app_…`) that has expired or is not for this address. It is answered on every route, public
ones included, with `WWW-Authenticate: Bearer error="invalid_token"`.

Fix: POST the refresh token to `/.whisk/oauth/token` with `grant_type=refresh_token` for a new
access token; when that answers `invalid_grant`, sign the person in again at
`/.whisk/oauth/authorize`.

```json
{"error":{"code":"NATIVE_TOKEN_INVALID","message":"The access token has expired.","fix":"POST the refresh token to /.whisk/oauth/token with grant_type=refresh_token for a new one; when that is refused too, sign the person in again at /.whisk/oauth/authorize.","docs":"https://skill.whisk.run/errors/NATIVE_TOKEN_INVALID"}}
```

## NATIVE_REDIRECT_UNKNOWN

Status: 400 · Surface: edge

When: a phone or desktop app's sign-in at `/.whisk/oauth/authorize` named a `redirect_uri` the
app's whisk.yaml does not list under `native.redirect_uris`. The page says so and never sends the
browser there.

Fix: List the redirect URI under `native.redirect_uris` in whisk.yaml and deploy, or send the one
already listed.

```json
{"error":{"code":"NATIVE_REDIRECT_UNKNOWN","message":"This sign-in asks to go back somewhere the app does not name.","fix":"List the redirect URI under native.redirect_uris in whisk.yaml and deploy, or send the one already listed.","docs":"https://skill.whisk.run/errors/NATIVE_REDIRECT_UNKNOWN","details":{"redirect_uri":"com.example.jobs:/signed-in"}}}
```

## TOKEN_EXPIRED

Status: 401 · Surface: api, git

When: the agent, deploy or service token has passed its expiry.

Fix: Run `whisk login` to obtain a fresh agent token. For CI, create a new token with
`whisk agent-token create` and update the `WHISK_TOKEN` secret in the CI system.

```json
{"error":{"code":"TOKEN_EXPIRED","message":"The agent token expired on 2026-10-07T09:12:00Z.","fix":"Run whisk login to obtain a new token.","docs":"https://skill.whisk.run/errors/TOKEN_EXPIRED","details":{"expired_at":"2026-10-07T09:12:00Z","kind":"agent"}}}
```

## TOKEN_REVOKED

Status: 401 · Surface: api, git

When: a human revoked the token from the dashboard, or the person it acted for left the org.

Fix: Run `whisk login`. If it was revoked deliberately, ask an owner or admin of the org why
before continuing.

```json
{"error":{"code":"TOKEN_REVOKED","message":"This token was revoked by ana@acme.example on 2026-09-30T14:02:11Z.","fix":"Run whisk login to obtain a new token, and ask ana@acme.example whether the revocation was intended.","docs":"https://skill.whisk.run/errors/TOKEN_REVOKED","details":{"revoked_at":"2026-09-30T14:02:11Z","revoked_by":"ana@acme.example"}}}
```

## TOKEN_SCOPE

Status: 403 · Surface: api, edge

When: the token is valid but not scoped to this org, this app, or this action. An agent token
does only what its grant scopes allow, even when the person it acts for may do more: deploying,
creating or changing apps and restoring or opening a database need `deploy`, declaring secrets
needs `secrets:declare`, and reading logs and error groups needs
`logs:read`. `details.required` names the missing scope and `details.token_scopes` lists the
token's own. Agent tokens never carry `secrets:read`, so reading a secret value always fails
with this code. An app's own token sending an event is refused with this code when it is tied
to no deploy the platform knows, and a workflow registration from an app's SDK is refused with it
when it names another app or any URL, at the top or on a step, other than the app's serve URL
(`details.field` names the first such field, `details.url` the serve URL). At an app's address,
a `whisk login` whose person is not an owner of the app's business is refused with this code
(`details.required` is `an owner's login or an agent token`), as is a login sent unsigned.

Fix: For an app's address, send the call with `whisk call` from the computer that ran
`whisk login` when your person owns the business, or else an agent token as `WHISK_TOKEN`.
Otherwise, use the org and app the token was issued for (`whisk whoami` shows them), or ask a human to
create a token with the needed scope with `whisk agent-token create --scopes`, or run
`whisk login`, which grants `deploy`, `logs:read` and `secrets:declare`. Send events with the
`WHISK_SERVICE_TOKEN` the container received, and leave the workflow SDK's serve origin and path
unset so it registers at the URL the platform gives it. Secret values can never
be read; declare the name and let a human set it.

```json
{"error":{"code":"TOKEN_SCOPE","message":"This token is scoped to app job-tracker and cannot act on app reporting-api.","fix":"Run whisk use acme/job-tracker, or ask an admin for a token scoped to reporting-api.","docs":"https://skill.whisk.run/errors/TOKEN_SCOPE","details":{"required":"app:01J9X4","token_scopes":["org:01J9W2","app:01J9X3","deploy"]}}}
```

## BUSINESS_NOT_IN_LOGIN

Status: 403 · Surface: api, git

When: a `whisk login` was used in a business it does not cover, though the person it acts for
belongs to that business. A login for all the person's businesses covers every business they
belong to, including ones they join later, except one they took off it; a login for one
business covers that business and the ones a person added to it. A person can add a business to
either without a new login, and `whisk whoami` names each business the login does not cover with
the same link. `details.url` is the page where they do it, `details.org` and
`details.org_name` name the business, `details.login` is the login's id and `details.device` the
computer it is bound to. The CLI prints this as `NEEDS_HUMAN` with the link.

Fix: Show the person `details.url`. They open it signed in, check the login is theirs by its
computer and when it was made, and tap Add; then retry. No new login is needed. Do not run
`whisk login` again for this.

```json
{"error":{"code":"BUSINESS_NOT_IN_LOGIN","message":"This login does not cover Northwind Bakery.","fix":"Ask the person to open https://whisk.run/me/logins/01J9Y2?add=northwind, check the login is theirs and tap Add Northwind Bakery, then retry. No new login is needed.","docs":"https://skill.whisk.run/errors/BUSINESS_NOT_IN_LOGIN","details":{"org":"northwind","org_name":"Northwind Bakery","url":"https://whisk.run/me/logins/01J9Y2?add=northwind","login":"01J9Y2","device":"ana-laptop"}}}
```

## TOKEN_SIGNATURE

Status: 401 · Surface: api, edge, git

When: the agent token is bound to the computer that ran `whisk login`, and the request did not
prove it came from there. On the API, the `Whisk-Signature` header is missing, cannot be read,
was made more than five minutes from the platform's clock, or does not match the request and
the token's key: the token was copied to another computer, or sent by something other than the
whisk CLI. At an app's address, the same holds for an owner's login that `whisk call` signs. On git, the bound token itself was given as the password, which git cannot sign.
`details.reason` is `missing`, `malformed`, `stale`, `mismatch` or (git) `git`, and
`details.device` names the computer the token belongs to.

Fix: Run `whisk login` again on this computer and use the whisk CLI or `whisk mcp`, which sign
every request; never copy the token elsewhere. For `stale`, set this computer's clock to the
right time. For git, use `whisk deploy`, or let `whisk git-credential` answer git (`whisk clone`
sets it up). For CI, use a token from `whisk agent-token create` in `WHISK_TOKEN`, which is not
bound.

```json
{"error":{"code":"TOKEN_SIGNATURE","message":"This token is bound to the computer that signed in, and this request carries no Whisk-Signature.","fix":"Run whisk login again on this computer, and use the whisk CLI (or whisk mcp) rather than sending the token yourself.","docs":"https://skill.whisk.run/errors/TOKEN_SIGNATURE","details":{"reason":"missing","device":"ana-laptop"}}}
```

## FORBIDDEN_ROLE

Status: 403 · Surface: api, git

When: the person is signed in but their org role does not allow the action. The authorisation
matrix is in the control plane specification: deploys need developer or above, secret values
need admin or above, members and access need admin or above, billing needs owner or billing.
An app's own service or container token has no org role: on a route that needs one it gets this
code, a message naming the routes it can call (its queue, uploads, customers and
email) and a fix pointing at `POST $WHISK_QUEUE_URL` for events. A deploy token only
pushes to git. On git, an agent token whose person is not in the app's org, or whose role does
not deploy (billing, member), is refused the push with this code, as the deploy route would
refuse it.

Fix: Ask an owner or admin of the org to perform the action or to change your role. The message
names the role that would be enough.

When the role allows the action and an agent token never may (changing billing, members,
exports), the message says it is the token's limit, `details.token` is `agent`, and the fix
says no token from `whisk login` or `whisk agent-token create` can do it and points at the
dashboard, where the person does it signed in. Where an assistant connected to Whisk may do it
(inviting someone, giving people access to an app), the fix names that too. An agent acting for an owner or
billing contact reads billing (`whisk billing`).

```json
{"error":{"code":"FORBIDDEN_ROLE","message":"Setting a secret value needs the owner, admin or developer role; you are billing.","fix":"Ask an owner, admin or developer of acme to set STRIPE_SECRET_KEY at https://whisk.run/o/acme/secrets, or to change your role.","docs":"https://skill.whisk.run/errors/FORBIDDEN_ROLE","details":{"required_any":["owner","admin","developer"],"role":"billing"}}}
```

## AGENT_CATEGORY

Status: 403 · Surface: api

When: an agent identity (a coding agent's own standing on the platform, acting for one person)
called a route in a category of change it does not hold. Every route is in one category: `read`,
`operate` (deploy, re-run, cancel, resolve feedback, take a restore point), `change` (add or
change records), `destroy` (replace or remove something the platform can undo) or `human`.
`human` covers who can do what, money, secret values, credentials and everything that cannot be
undone, and no agent identity may ever hold it. Naming a code to run destructive SQL with
`whisk db query` needs `destroy`. `details.required` is the category the route needs and
`details.categories` the identity's own.

Fix: For `human`, ask your person to do it signed in at the dashboard; nothing makes an agent
able to. For any other category, ask your person to add it to the identity where they manage
it. The change applies to your next request; your credential stays the same.

```json
{"error":{"code":"AGENT_CATEGORY","message":"This agent identity does not hold the Destructive category.","fix":"Ask your person to add Destructive to the identity, or to do this signed in.","docs":"https://skill.whisk.run/errors/AGENT_CATEGORY","details":{"required":"destroy","categories":["read","operate","change"]}}}
```

## AGENT_PAUSED

Status: 403 · Surface: api

When: the agent identity this credential belongs to is paused. Its person paused it, and every
request it makes is refused until they resume it.

Fix: Stop and tell your person the identity is paused; only they resume it. Do not look for
another credential to carry on with.

```json
{"error":{"code":"AGENT_PAUSED","message":"The agent identity this credential belongs to is paused.","fix":"Stop and tell your person; only they resume it.","docs":"https://skill.whisk.run/errors/AGENT_PAUSED","details":{"identity":"Claude"}}}
```

## ORG_PENDING_LIMIT

Status: 403 · Surface: api

When: the org has not been confirmed by a human yet. Pending orgs can deploy previews but
cannot set custom domains, send email or deploy to production.

Fix: Ask the human to confirm the account with their email at the URL in `details`. Deploy a
preview meanwhile with `whisk deploy --env preview`.

```json
{"error":{"code":"ORG_PENDING_LIMIT","message":"Custom domains are not available until the account is confirmed.","fix":"Ask the account owner to confirm at https://whisk.run/welcome?org=acme, then retry. A preview deploy works now: whisk deploy --env preview.","docs":"https://skill.whisk.run/errors/ORG_PENDING_LIMIT","details":{"expires_at":"2026-09-09T10:00:00Z","confirm_url":"https://whisk.run/welcome?org=acme"}}}
```

## ORG_FROZEN

Status: 403 · Surface: api, git

When: the org is frozen: for non-payment, by the platform's team, or because nobody used a free org
for 90 days. Apps serve a maintenance page, deploys are refused, export still works.

Fix: For non-payment, ask the billing contact to update the payment method at the billing URL.
For inactivity, any member signing in to the dashboard, or a member's agent calling the API or
pushing, wakes the org first, so this is answered only to an app's visitors. Export is available
at any time with `whisk export`.

```json
{"error":{"code":"ORG_FROZEN","message":"acme is frozen because the invoice for August is unpaid.","fix":"Ask the billing contact to pay at https://whisk.run/o/acme/billing. Apps resume within a minute of payment. whisk export works while frozen.","docs":"https://skill.whisk.run/errors/ORG_FROZEN","details":{"frozen_at":"2026-09-01T00:00:00Z","shred_at":"2026-10-01T00:00:00Z"}}}
```

## ORG_STATUS_REFUSED

Status: 409 · Surface: api

When: the business's status does not allow the change asked for: restoring a business that is
not being deleted, restoring one being deleted because a payment failed or by Whisk, freezing
one that is being deleted, or anything on a business that is already shredded.

Fix: Read the message: a business deleted for a failed payment is restored by paying what is
owed on the billing page; one deleted by Whisk only through support.

```json
{"error":{"code":"ORG_STATUS_REFUSED","message":"This business is being deleted because a payment failed.","fix":"Pay what is owed on the billing page; that restores it.","docs":"https://skill.whisk.run/errors/ORG_STATUS_REFUSED","details":{"status":"shredding"}}}
```

## ADDRESS_BLOCKED

Status: 403 · Surface: edge

When: something on the request's network address asked three times within ten minutes for paths
only an attacker's scanner asks for (WordPress, PHP, secrets or version control files such as
`/.env` and `.git`), or with a known attack tool's user agent, so the edge is not answering
requests from it on any Whisk address for a while: an hour the first time, a day if it does so
again within 30 days, a week after that, and never more than an hour for an address people are
seen using. A browser opening a page from that address is shown a short browser check instead
(the page carries this code) and, once it passes, gets through for a day. Shared and private
networks' own addresses, and coding agents' shared outbound addresses, are never blocked.

Fix: Open the page in a browser, which passes a short check; otherwise try again later or use
another network. Never request those paths.

```json
{"error":{"code":"ADDRESS_BLOCKED","message":"This network address is blocked for a while because something on it asked for addresses only attackers ask for.","fix":"Open the page in a browser, which passes a short check; otherwise try again later or use another network.","docs":"https://skill.whisk.run/errors/ADDRESS_BLOCKED","details":{}}}
```

## ORG_UNDER_REVIEW

Status: 403 · Surface: api, git, edge, hooks, deploy

When: a check found an app of the business that looks like a scam or malware, or the business
was started by a person or computer already held, so it is paused until Whisk reviews
it. Apps show a review page; deploys, new apps, previews, app email and
webhooks are refused. Export still works.

Fix: Nothing to do: the owners were emailed what the check found. Whisk reviews every held
business within 24 hours and releases it if the check was wrong. Write to support@whisk.run if
it is urgent.

```json
{"error":{"code":"ORG_UNDER_REVIEW","message":"acme is paused while Whisk reviews it.","fix":"Nothing to do: the owners were emailed what the check found. Whisk reviews every held business within 24 hours and releases it if the check was wrong. Write to support@whisk.run if it is urgent.","docs":"https://skill.whisk.run/errors/ORG_UNDER_REVIEW","details":{"org":"acme"}}}
```

## DEPLOYS_PAUSED

Status: 503 · Surface: api, git, deploy

When: Whisk paused every deploy while it deals with a problem of its own. Apps keep running what
they run, and a deploy already under way waits and goes on by itself.

Fix: Nothing to do in the app: push again in a while.

```json
{"error":{"code":"DEPLOYS_PAUSED","message":"Deploys are paused across Whisk while a problem is dealt with. Your apps keep running.","fix":"Nothing to do in the app: push again in a while.","docs":"https://skill.whisk.run/errors/DEPLOYS_PAUSED","details":{}}}
```

## ACCOUNT_BANNED

Status: 403 · Surface: api, auth

When: someone signed in, or tried to, as a person Whisk has banned for abusing the platform. A
ban covers the person's inbox at every spelling of it (a `+tag`, or dots in a Gmail address), and
it ends every session and token they held.

Fix: Nothing to do in an app or an agent: the account cannot be used. Write to
support@whisk.run if you think this is a mistake.

```json
{"error":{"code":"ACCOUNT_BANNED","message":"Whisk has banned this account.","fix":"Write to support@whisk.run if you think this is a mistake.","docs":"https://skill.whisk.run/errors/ACCOUNT_BANNED","details":{}}}
```

## ACCOUNT_LAST_OWNER

Status: 409 · Surface: api, cli

When: a person asked to delete their own account (`DELETE /v1/me`, `whisk account delete`) while
they are the only active owner of one or more businesses, which would be left with nobody in
charge. `details.orgs` names each business, with its People and settings pages.

Fix: For each business named, make someone else an owner on its People page, or delete the
business in its settings, then delete your account again.

```json
{"error":{"code":"ACCOUNT_LAST_OWNER","message":"You are the only owner of Acme (acme), so deleting your account would leave it with nobody in charge.","fix":"For each business named, make someone else an owner on its People page, or delete the business in its settings, then delete your account again.","docs":"https://skill.whisk.run/errors/ACCOUNT_LAST_OWNER","details":{"orgs":[{"org":"acme","name":"Acme","people_url":"https://whisk.run/o/acme/people","settings_url":"https://whisk.run/o/acme/settings"}]}}}
```

## PLAN_LIMIT_APPS

Status: 402 · Surface: api

When: a production deploy of an app the business's plan has no room for: another app past the
plan's app count, or an app paused because the business runs more live apps than its plan
includes. The push is stored and nothing builds; the app is paused and serves nobody until the
plan has room, when what was pushed goes live.

Fix: Delete an unused app with `whisk apps delete`, or ask an owner to upgrade the plan at the
billing URL or make this app the active one on its page.

```json
{"error":{"code":"PLAN_LIMIT_APPS","message":"The Team plan allows 10 apps and acme has 10.","fix":"Delete an app you no longer need with whisk apps delete <slug>, or ask an owner to upgrade at https://whisk.run/o/acme/billing.","docs":"https://skill.whisk.run/errors/PLAN_LIMIT_APPS","details":{"limit":10,"current":10,"plan":"team"}}}
```

## FREE_APP_TAKEN

Status: 402 · Surface: api, git, cli

When: the first production deploy of an app in a business on the Free plan that has no free app.
A person or work email domain holds at most one free app, so a further business on Free has none. A further business can be created and can
deploy previews, but publishes only on a paid plan or during a trial it has running.
An app moved into such a business, or pushed to it, is paused and serves nobody until the
business is on a paid plan, when what was pushed goes live. `details.held_by` names the business
that has the free app. A push to the default branch that would be that deploy is stored, builds
nothing and prints this error, so `whisk deploy` fails at once.

Fix: Ask an owner to choose a paid plan on the business's billing page. Preview deployments keep working meanwhile.

```json
{"error":{"code":"FREE_APP_TAKEN","message":"Acme Labs has no free app: each person and each work email domain gets one, and Acme Ltd already has it.","fix":"Choose a paid plan for Acme Labs on its billing page. Preview deployments remain available.","docs":"https://skill.whisk.run/errors/FREE_APP_TAKEN","details":{"held_by":"Acme Ltd"}}}
```

## DRAFT_SIGN_IN

Status: 401 · Surface: api

When: a chat assistant that is not signed in asks to publish a draft, or for anything else that
needs a business: the person's draft stays as it is, and publishing it waits for them to sign up.
`details.claim_url` is the draft's own sign-up page.

Fix: Ask the person to connect Whisk when the assistant offers it, or to open the claim_url and
sign up there. The draft moves into their new business and is published.

```json
{"error":{"code":"DRAFT_SIGN_IN","message":"Publishing Job Tracker needs a Whisk account.","fix":"Ask the person to connect Whisk, or to sign up at https://whisk.run/drafts/k3x9q2m7, then call deploy_app again.","docs":"https://skill.whisk.run/errors/DRAFT_SIGN_IN","details":{"app":"job-tracker","claim_url":"https://whisk.run/drafts/k3x9q2m7"}}}
```

## DRAFT_ONE_AT_A_TIME

Status: 409 · Surface: api

When: a chat assistant that is not signed in asks to build a second app while the person's first
draft is still waiting to be claimed. A person keeps one draft at a time.

Fix: Keep changing the draft named in `details.app`, or ask the person to sign up and publish it
first.

```json
{"error":{"code":"DRAFT_ONE_AT_A_TIME","message":"A draft of Job Tracker is already waiting, and a person keeps one draft at a time.","fix":"Keep changing job-tracker with build_draft, or ask the person to sign up to publish it.","docs":"https://skill.whisk.run/errors/DRAFT_ONE_AT_A_TIME","details":{"app":"job-tracker"}}}
```

## DRAFT_BUILDS_USED

Status: 429 · Surface: api

When: a chat assistant that is not signed in asks for another draft build after the person has
had every build a draft allows. Signing up lifts the limit.

Fix: Ask the person to sign up to publish the draft and keep building.

```json
{"error":{"code":"DRAFT_BUILDS_USED","message":"This person's drafts have had their 50 builds.","fix":"Ask the person to sign up at https://whisk.run/drafts/k3x9q2m7 to publish it and keep building.","docs":"https://skill.whisk.run/errors/DRAFT_BUILDS_USED","details":{"limit":50,"claim_url":"https://whisk.run/drafts/k3x9q2m7"}}}
```

## DRAFTS_BUSY

Status: 429 · Surface: api

When: more drafts were started in the last hour, across everyone not signed in, than Whisk
builds before people sign up, or one internet address started five in a day. Drafts already
started keep building.

Fix: Ask the person to sign up to Whisk and build the app in their business, or try again in an
hour.

```json
{"error":{"code":"DRAFTS_BUSY","message":"Whisk started as many drafts as it builds in an hour.","fix":"Ask the person to sign up to Whisk and build the app in their business, or try again in an hour.","docs":"https://skill.whisk.run/errors/DRAFTS_BUSY","details":{"limit":30}}}
```

## DRAFT_STORED

Status: 409 · Surface: api

When: a chat assistant that is not signed in asks to build a draft nobody kept within its seven
days. The app is switched off and stored until `details.deleted_at`, then deleted.

Fix: Ask the person to sign up at `details.claim_url`. The app comes back as it was, in their
business.

```json
{"error":{"code":"DRAFT_STORED","message":"Job Tracker was not kept within seven days, so it is switched off and stored until 4 January 2027.","fix":"Ask the person to sign up at https://whisk.run/drafts/k3x9q2m7: the app comes back as it was, in their business.","docs":"https://skill.whisk.run/errors/DRAFT_STORED","details":{"app":"job-tracker","claim_url":"https://whisk.run/drafts/k3x9q2m7","deleted_at":"2027-01-04T00:00:00Z"}}}
```

## DRAFT_GONE

Status: 410 · Surface: api

When: a draft's sign-up page was opened after the draft was claimed or deleted. A draft nobody
claims is deleted two weeks after it was started. Also when a `draft_key` answers to no draft.

Fix: Ask the chat assistant to build the app again.

```json
{"error":{"code":"DRAFT_GONE","message":"Nobody signed up to keep this draft, so it was deleted two weeks after it was started.","fix":"Ask the chat assistant to build the app again.","docs":"https://skill.whisk.run/errors/DRAFT_GONE","details":{}}}
```

## PRIVATE_START_ENDED

Status: 402 · Surface: api, git, cli

When: a production deploy, or making an app the active one, in a business on the private start
once its first days of building privately are over (the plan's `private_days`, counted from when
the business was created). Its apps are paused and serve nobody, with their code and data kept;
a push to the default branch is stored and builds nothing. They go live with what was pushed as
soon as the business picks a plan. `details.private_days` is how many days it had.

Fix: Ask an owner to pick a plan on the business's billing page. Preview deployments keep working meanwhile.

```json
{"error":{"code":"PRIVATE_START_ENDED","message":"Acme's apps are paused until it picks a plan.","fix":"Pick a plan for Acme on its billing page. Preview deployments keep working.","docs":"https://skill.whisk.run/errors/PRIVATE_START_ENDED","details":{"plan":"private","private_days":7}}}
```

## PLAN_LIMIT_MEMBERS

Status: 402 · Surface: api

When: inviting another member or guest would exceed the plan's seat count.

Fix: Remove someone who has left, or ask an owner to upgrade the plan.

```json
{"error":{"code":"PLAN_LIMIT_MEMBERS","message":"The Team plan allows 25 people and acme has 25.","fix":"Remove someone who has left with whisk members remove <email>, or ask an owner to upgrade at https://whisk.run/o/acme/billing.","docs":"https://skill.whisk.run/errors/PLAN_LIMIT_MEMBERS","details":{"limit":25,"current":25,"plan":"team"}}}
```

## PLAN_LIMIT_EMAIL_DOMAINS

Status: 402 · Surface: api

When: an app registers a sending domain of its own for a customer (`POST
/v1/orgs/<org>/apps/<app>/email/domains`) while the business's apps already hold as many as the
plan's `app_email_domains` allows together: Starter 25, Team 250, Business 1,000.

Fix: Remove a domain no customer sends from any more, by its id, or ask an owner to upgrade.

```json
{"error":{"code":"PLAN_LIMIT_EMAIL_DOMAINS","message":"The Starter plan allows 25 sending domains across a business's apps, and this business's apps hold 25.","fix":"Remove a domain no customer sends from any more by its id, or ask an owner to upgrade at https://whisk.run/o/acme/billing.","docs":"https://skill.whisk.run/errors/PLAN_LIMIT_EMAIL_DOMAINS","details":{"limit":25,"current":25,"plan":"starter"}}}
```

## PLAN_LIMIT_PREVIEWS

Status: 402 · Surface: api, cli

When: starting a preview for a branch would give the app more previews than the plan allows: one
per app on the free app, three per app on every paid plan. A branch that already has a preview
never counts against it. `details.previews` names the app's previews.

Fix: Remove a preview nobody needs with `whisk envs delete preview:<branch>` (or delete its
branch), or wait for one to expire; on the free app, an owner can choose a paid plan for three.

```json
{"error":{"code":"PLAN_LIMIT_PREVIEWS","message":"crm already has 1 preview, the most the Free plan allows for one app.","fix":"Remove one with whisk envs delete preview:<branch> (or delete its branch), then start this one again. Paid plans allow 3 previews per app.","docs":"https://skill.whisk.run/errors/PLAN_LIMIT_PREVIEWS","details":{"limit":1,"plan":"free","previews":["preview:new-invoice-screen"]}}}
```

## PRODUCTION_NEEDS_MAIN

Status: 409 · Surface: api, cli

When: a deploy to production named a branch other than `main` (or `master`), or a commit or build
that the app's default branch does not contain. Only the default branch goes live; any other branch
runs as a preview at its own address. Returning to one of production's own earlier deploys (a
rollback) is always allowed.

Fix: Merge the branch into `main`, then run `whisk deploy` from `main`. To show the branch without
putting it live, run `whisk deploy` from the branch, which starts its preview.

```json
{"error":{"code":"PRODUCTION_NEEDS_MAIN","message":"Only main goes live; new-invoice-screen is a branch.","fix":"Merge new-invoice-screen into main, then run whisk deploy from main. To show it without putting it live, run whisk deploy from new-invoice-screen for a preview.","docs":"https://skill.whisk.run/errors/PRODUCTION_NEEDS_MAIN","details":{"branch":"new-invoice-screen"}}}
```

## PREVIEW_NO_WORKFLOWS

Status: 409 · Surface: api

When: a preview's container called the workflow API: sending an event, registering functions or
recording a run's steps. Previews run no workflows, scheduled functions or events, so a branch's
code never starts production's runs or replaces its functions.

Fix: Test functions locally with `whisk dev`, or merge the branch into `main` and deploy it when
it is ready. In code, skip sending events when `WHISK_ENV` starts with `preview:`.

```json
{"error":{"code":"PREVIEW_NO_WORKFLOWS","message":"Previews run no workflows, scheduled functions or events; this call was not sent.","fix":"Test functions locally with whisk dev, or merge the branch into main and deploy it. Skip sending events when WHISK_ENV starts with preview:.","docs":"https://skill.whisk.run/errors/PREVIEW_NO_WORKFLOWS","details":{"environment":"preview:new-invoice-screen"}}}
```

## PLAN_LIMIT_RUNS

Status: 402 · Surface: api, run

When: the org has used its monthly workflow run allowance on a plan without run overage. The
event is kept, not lost: the platform holds it and delivers it, in order, when the month turns or
the plan changes, and the answer is 402 so the sender knows its run has not started. A scheduled
function is started by the engine on its own clock and is counted but never held.

Fix: Ask an owner to upgrade or to enable overage at the billing URL. Reduce runs by batching
events or removing a chatty cron.

```json
{"error":{"code":"PLAN_LIMIT_RUNS","message":"acme has used 50,000 of 50,000 runs this month; new runs are queued.","fix":"Ask an owner to enable overage or upgrade at https://whisk.run/o/acme/billing. Runs resume on 2026-10-01T00:00:00Z otherwise.","docs":"https://skill.whisk.run/errors/PLAN_LIMIT_RUNS","details":{"limit":50000,"used":50000,"resets_at":"2026-10-01T00:00:00Z"}}}
```

## PLAN_DOWNGRADE_BLOCKED

Status: 409 · Surface: api, cli

When: an owner asked to move to a plan the org does not fit: more apps, members or storage than
it includes, or a feature switched on that it does not include (single sign-on, Promoted apps).
`details.over` names each limit with what the org has and what the plan allows;
`details.features` names each feature to switch off first (`sso`, `promoted`).

Fix: Delete what the smaller plan does not include and switch off the features it lacks (single
sign-on in the business's settings, Promoted apps on each app's page), then change the plan
again.

```json
{"error":{"code":"PLAN_DOWNGRADE_BLOCKED","message":"acme has 12 apps and the Starter plan includes 10.","fix":"Delete 2 apps you no longer need with whisk apps delete <slug>, then change the plan again.","docs":"https://skill.whisk.run/errors/PLAN_DOWNGRADE_BLOCKED","details":{"plan":"starter","over":[{"limit":"apps","has":12,"allows":10}]}}}
```

```json
{"error":{"code":"PLAN_DOWNGRADE_BLOCKED","message":"Acme has single sign-on on and the Starter plan does not include it.","fix":"Turn single sign-on off at https://whisk.run/o/acme/settings (members then sign in with their own email), then change the plan again.","docs":"https://skill.whisk.run/errors/PLAN_DOWNGRADE_BLOCKED","details":{"plan":"starter","over":[],"features":["sso"]}}}
```

## PLAN_FEATURE

Status: 402 · Surface: api

When: the action needs a plan setting the org's plan does not include: a custom domain
(`custom_domains`), keeping an app awake (`always_on`), or a manifest setting the plan lacks
(`storage`, `email`, `customer_identity`), company sign-in (`sso`), forwarding logs to the
org's own log service (`log_forwarding`), setting or changing the org's own storage bucket,
which also receives the backup copy (`own_bucket`, Business only; sending the bucket the org
already has again with new keys is allowed on any plan), checking an app's packages now
(`package_scanning`), serving an app through the CDN (`cdn`; a Promoted app has it on any plan
with their price), making an app a Promoted app
(`promoted`), an app registering sending domains of its own for its customers
(`app_email_domains`, on every plan with custom domains), or an app's inbox receiving at the
business's own domain (`inbox`, Team and above). `details.setting` names it and `details.plan`
the plan. `kv` on a plan without it is not refused: the app deploys without a cache and `W080`
says so; nor is `inbox`: the app deploys and every message to it is dropped as `not_on_plan`
(doctor-rules.md).

Fix: Ask an owner to upgrade the plan at the billing URL, or stop using the setting. For `cdn` on
a plan with Promoted apps, making the app a Promoted app also includes it.

```json
{"error":{"code":"PLAN_FEATURE","message":"Custom domains are not included in the Free plan.","fix":"Ask an owner to upgrade at https://whisk.run/o/acme/billing.","docs":"https://skill.whisk.run/errors/PLAN_FEATURE","details":{"setting":"custom_domains","plan":"free"}}}
```

## CARD_NEEDED

Status: 402 · Surface: api

When: giving an app Boost or making it a Promoted app, which is charged at once for the days to
the business's next billing day, making a copy of a priced product,
whose first month is free for the business's first copy and charged at once for any later one
(`details.product`), or adding an entity to a copy priced per entity, which is charged at once for
the rest of the month paid for, found no card to charge (`details.reason: none`), or the card was declined
or wanted the bank's confirmation (`details.reason: declined`). Nothing was charged and the app
is unchanged, or no copy was made. `details.card_url` is a page to give a card on, which comes
back to the app, to the product's page, or to the app the copy was being added to.

Fix: Add a card at `details.card_url`, then boost or promote the app, or add the copy or the
entity, again.

```json
{"error":{"code":"CARD_NEEDED","message":"Acme has no card to charge Boost to.","fix":"Add a card at https://whisk.run/o/acme/billing/pay/pay_x8Hq2, then boost the app.","docs":"https://skill.whisk.run/errors/CARD_NEEDED","details":{"reason":"none","card_url":"https://whisk.run/o/acme/billing/pay/pay_x8Hq2"}}}
```

## PROMOTED_APP_REQUIRED

Status: 409 · Surface: deploy, cli

When: the app uses what only a Promoted app has (more than one worker, or one worker on the free
plan) and is not a Promoted app in force, or it says `b2b: true` and its business is on the free
plan and it is not a Promoted app. Its production deploy is blocked; previews of workers run.
`details.dashboard` is the app's page, whose Promoted card makes it one. An app that uses neither
is never blocked for want of a promotion, whatever its whisk.yaml says.

Fix: Ask an owner or billing contact to make the app a Promoted app at the URL; never promote it
yourself, since it is charged. The blocked deploy goes live on its own once it is one. If the
business chose not to promote it, run the work as functions instead of `workers`, or remove
`b2b: true`, and deploy again.

```json
{"error":{"code":"PROMOTED_APP_REQUIRED","message":"Trade ordering comes with any paid plan or a Promoted app, and kiwi-shop's business has neither yet.","fix":"Move the business to any paid plan at https://whisk.run/o/acme/billing and deploy again, or ask an owner or billing contact to make kiwi-shop a Promoted app at https://whisk.run/o/acme/apps/kiwi-shop, and the deploy goes live on its own.","docs":"https://skill.whisk.run/errors/PROMOTED_APP_REQUIRED","details":{"dashboard":"https://whisk.run/o/acme/apps/kiwi-shop"}}}
```

## OWN_SIGNIN_NOT_PROMOTED

Status: - · Surface: deploy (a warning), cli

When: the deploy went live, but every route of the app is public (`routes.public` covers `/**`)
and its code or pages ask for a password, so it runs its own sign-in, which only a Promoted app
may do. The app is neither a Promoted app in force nor a shop (`commerce: medusa`). It is a warning on the deploy (`warnings`), not a
failure: the app serves. `details.dashboard` is the app's page, where an owner or billing
contact makes it a Promoted app; `details.rule` is doctor's matching rule, W106.

Fix: If the app must keep its own sign-in, ask an owner or billing contact to make it a Promoted
app at the URL; never promote it yourself, since it is
charged. Otherwise remove the password field and list under `routes.public` only the routes that
must be public, and the platform signs people in.

```json
{"error":{"code":"OWN_SIGNIN_NOT_PROMOTED","message":"Every route of crm is public (routes.public covers /**) and it asks for a password, so it runs its own sign-in, which only a Promoted app may do; it still deploys.","fix":"If crm must keep its own sign-in, ask an owner or billing contact to make it a Promoted app at https://whisk.run/o/acme/apps/crm (it is charged, so it is their choice). Otherwise remove the password field and list under routes.public only the routes that must be public, and the platform signs people in.","docs":"https://skill.whisk.run/errors/OWN_SIGNIN_NOT_PROMOTED","details":{"rule":"W106","dashboard":"https://whisk.run/o/acme/apps/crm"}}}
```

## B2B_UNAVAILABLE

Status: 409 · Surface: deploy, cli

When: the app's whisk.yaml says `b2b: true` (the shop template's trade ordering)
and Whisk will not give it to this build: the business is on the free plan, the app is not a
Promoted app in force, and the deploy is a preview (`details.reason` `plan`; a production deploy waits as
`PROMOTED_APP_REQUIRED` instead), the build does not use a Dockerfile (`dockerfile`), or this
Whisk does not carry trade ordering, as a developer's own build does not (`not_carried`).

Fix: For `plan`, move the business to any paid plan, or ask an owner or billing contact to make
the app a Promoted app at the URL in `details.dashboard`, then deploy again. For `dockerfile`, keep the shop template's Dockerfile.
For `not_carried`, remove `b2b: true`; the shop works without trade ordering.

```json
{"error":{"code":"B2B_UNAVAILABLE","message":"Trade ordering comes with any paid plan or a Promoted app, and kiwi-shop's business has neither yet.","fix":"Move the business to any paid plan, or ask an owner or billing contact to make kiwi-shop a Promoted app at https://whisk.run/o/acme/apps/kiwi-shop, then deploy again.","docs":"https://skill.whisk.run/errors/B2B_UNAVAILABLE","details":{"reason":"plan","dashboard":"https://whisk.run/o/acme/apps/kiwi-shop"}}}
```

## CMS_UNAVAILABLE

Status: 503 · Surface: app

When: a request to the shop template's site editor (`/cms`) reached the shop
while its editor was starting or starting again. The shop starts it again by itself.

Fix: Try again in a few seconds, as `Retry-After` says. If it lasts, read the app's logs for the
lines starting `cms:`.

```json
{"error":{"code":"CMS_UNAVAILABLE","message":"The site editor is starting.","fix":"Try again in a few seconds.","docs":"https://skill.whisk.run/errors/CMS_UNAVAILABLE"}}
```

## APP_UNPAID

Status: 402 · Surface: api

When: a deploy or a resume of an app Whisk paused because the month its business pays ahead for
it went unpaid for the payment grace. The edge answers its hostnames with the plain paused page, and the
business's other apps run on. Paying the month resumes it within a minute.

Fix: Ask the billing contact to pay the open invoice at the business's billing page, then deploy
again.

```json
{"error":{"code":"APP_UNPAID","message":"crm is paused because its month is unpaid.","fix":"Ask the billing contact to pay the open invoice at https://whisk.run/o/acme/billing, then deploy again.","docs":"https://skill.whisk.run/errors/APP_UNPAID","details":{"app":"crm"}}}
```

## MANAGED_UNAVAILABLE

Status: 409 · Surface: api

When: the business cannot add this product: its plan does not include it
(`details.reason: plan`), the product has a price and the business is inside its free trial
(`details.reason: trial`), or the product was retired (`details.reason: retired`).

Fix: For `plan`, an owner or billing contact chooses a plan that includes it on the billing page.
For `trial`, end the trial or choose a plan first. A retired product cannot be added.

```json
{"error":{"code":"MANAGED_UNAVAILABLE","message":"The ERP link is not included in the Free plan.","fix":"An owner or billing contact can choose a plan that includes it at https://whisk.run/o/acme/billing, then add it.","docs":"https://skill.whisk.run/errors/MANAGED_UNAVAILABLE","details":{"product":"erp-link","reason":"plan","plan":"free"}}}
```

## MANAGED_NO_RELEASE

Status: 409 · Surface: api

When: a business asked to add a product that has no release ready for customers yet.

Fix: Try again later; nothing in the business needs to change.

```json
{"error":{"code":"MANAGED_NO_RELEASE","message":"The ERP link has no release ready yet.","fix":"Try again later.","docs":"https://skill.whisk.run/errors/MANAGED_NO_RELEASE","details":{"product":"erp-link"}}}
```

## MANAGED_COPY_EXISTS

Status: 409 · Surface: api

When: a business asked to add a product it already has a copy of, or while that product is still being added to it. A business keeps one copy of each product, so a repeated or retried add never makes, or bills, a second.

Fix: Use the copy the business has. To start again, delete it first, then add the product.

```json
{"error":{"code":"MANAGED_COPY_EXISTS","message":"The business already has The ERP link as erp-link.","fix":"Use erp-link. To start again, delete erp-link first, then add erp-link.","docs":"https://skill.whisk.run/errors/MANAGED_COPY_EXISTS","details":{"product":"erp-link","app":"erp-link"}}}
```

## MANAGED_SOURCE_IN_USE

Status: 409 · Surface: api

When: someone asked to delete the source app of a product that still has copies.

Fix: Whisk retires the product first; its copies stay on their last release.

```json
{"error":{"code":"MANAGED_SOURCE_IN_USE","message":"erp-link is the source of the ERP link, which 12 businesses use.","fix":"Retire the product first, then delete the app.","docs":"https://skill.whisk.run/errors/MANAGED_SOURCE_IN_USE","details":{"product":"erp-link","copies":12}}}
```

## BRANCH_RESERVED

Status: 409 · Surface: git, api

When: a push would make, move or delete the `upstream` branch of an app that follows one of
Whisk's products, or a preview was asked for on it. That branch is where Whisk puts the product's
releases, one commit a release, and only Whisk moves it. An app that follows no product has no
such rule: a branch of that name is its own.

Fix: Work on a branch of your own. To take a release, run `whisk managed merge` with `main`
checked out (or `git fetch whisk`, `git merge whisk/upstream`) and run `whisk deploy`. To try a
release first, make a branch from `whisk/upstream`, push it and start its preview.

```json
{"error":{"code":"BRANCH_RESERVED","message":"upstream is where Whisk puts CRM's releases in crm's repository, so nothing else moves it.","fix":"Work on a branch of your own. To take a release, run whisk managed merge with main checked out (or git fetch whisk, git merge whisk/upstream), then whisk deploy. To try one first, make a branch from whisk/upstream, push it and start its preview.","docs":"https://skill.whisk.run/errors/BRANCH_RESERVED","details":{"app":"crm","branch":"upstream"}}}
```

## CHANGE_NOTE_INVALID

Status: 400 · Surface: api, cli, git

When: a deploy's note does not fit the shape the business reads it in. A note is a title of at most
72 characters and up to 12 lines under it of at most 160 characters each. A deploy that gives
`title` and `changes` is refused when they do not fit, and so is `whisk deploy -m`. A commit pushed
with git, or an older client's `message`, deploys with its note fitted: a long title becomes its
first sentence or the words before its colon, and the rest moves under it. The push answers a
`whisk:` line, and the API answers `note_advice`. `details.problems` lists each thing that does not
fit.

Fix: Give the change a title of at most 72 characters that says what people will notice, such as
"Invoices can be paid by card". Put each thing that changed on a line of its own under it, at most
12 lines of 160 characters, in the words of the people who use the app.

```json
{"error":{"code":"CHANGE_NOTE_INVALID","message":"The change's title is 204 characters, and a title is at most 72.","fix":"Give the change a title of at most 72 characters that says what people will notice, such as \"Invoices can be paid by card\". Put each thing that changed on a line of its own under it, at most 12 lines of 160 characters, in the words of the people who use the app.","docs":"https://skill.whisk.run/errors/CHANGE_NOTE_INVALID","details":{"problems":["The change's title is 204 characters, and a title is at most 72."]}}}
```

## CHANNEL_INVALID

Status: 400 · Surface: api, cli

When: an app that follows one of Whisk's products as the business's own code was given a release
channel that is none of instant, fast or standard. `details.channels` lists them.

Fix: Choose `fast` (every release offered for you to apply with `whisk managed update`) or
`standard` (only stable releases, applied by themselves). `instant` applies every release as it
comes, and only a person chooses it, signed in at the dashboard.

```json
{"error":{"code":"CHANNEL_INVALID","message":"\"weekly\" is not a release channel.","fix":"Choose instant (every release applied as it comes), fast (every release offered for you to apply) or standard (only stable releases, applied by themselves).","docs":"https://skill.whisk.run/errors/CHANNEL_INVALID","details":{"channel":"weekly","channels":["instant","fast","standard"]}}}
```

## FORK_CHANGED

Status: 409 · Surface: api, cli

When: Whisk was asked to bring an app that follows one of its products up to the product's newest
release, and the app's code is no longer a release as Whisk made it: the business has commits of
its own on `main`. Whisk moves `main` only from one release straight to a later one, so it never
decides how the business's changes and a release go together. `details.release` is the release
the code is built on (absent when it shares none) and `details.newest` the product's newest.

Fix: Run `whisk managed merge` in a checkout of the app's code, which brings the release in and
names each of the business's changes it meets (or `git fetch whisk`, `git merge
whisk/upstream`; code that holds none of the product's releases is merged that way). Settle any
conflicts so both the business's changes and the release still do what they were meant to, run
the tests, then `whisk deploy`.

```json
{"error":{"code":"FORK_CHANGED","message":"crm has changes of its own since CRM release 3, so Whisk does not move its code to release 5.","fix":"Run whisk managed merge in a checkout of crm's code, which brings the release in and names each change of the business's it meets (or git fetch whisk, git merge whisk/upstream), settle any conflicts, run the tests, then whisk deploy.","docs":"https://skill.whisk.run/errors/FORK_CHANGED","details":{"app":"crm","product":"crm","release":3,"newest":5}}}
```

## MERGE_CONFLICT

Status: - · Surface: cli

When: `whisk managed merge` merged a product's newest release into a checkout of a fork, and git
left files to settle that both the release and the business changed. The merge is under way and
nothing is committed. `details.conflicts` names each file with the changes whose records in
`custom/changes` name it, each with what the business asked for, the checks that prove it and the
release's notes on what moved that its own lines use (`moved`, each with those lines in `uses`);
a file with no change named is one the business changed with no record. `details.met` is every
change the release meets, as a merge that finishes answers it, and `details.unrecorded` the files
the release changed that the business changed with no record. `details.release` is the release
being merged and `details.from` the one the branch held.

Fix: Settle each file so the release and the change it belongs to both still do what they were
for, `git add` the files and `git commit`, run the checks the changes name and the app's tests,
then `whisk deploy`. `git merge --abort` puts the branch back as it was.

```json
{"error":{"code":"MERGE_CONFLICT","message":"Merging CRM release 3 left 1 file(s) to settle: src/deals/won.ts.","fix":"Settle each file so the release and the change it belongs to both still do what they were for (details.conflicts names each change with what it asked for), git add the files and git commit, run the checks, then whisk deploy. git merge --abort puts the branch back as it was.","docs":"https://skill.whisk.run/errors/MERGE_CONFLICT","details":{"release":"CRM release 3","from":"CRM release 2","conflicts":[{"file":"src/deals/won.ts","changes":[{"name":"tell-the-warehouse","asked":"When a deal is won, tell the warehouse.","files":["src/deals/won.ts"],"moved":[{"id":"deal-won-at","moved":[{"from":"deals.won_at","to":"deals.closed_at"}],"values":"Every date is kept.","fix":"Read closed_at where you read won_at.","uses":[{"file":"custom/server/warehouse.ts","line":2,"text":"post(deal.won_at);"}]}],"checks":["custom/server/test/warehouse.test.ts"]}]}],"met":[{"name":"tell-the-warehouse","asked":"When a deal is won, tell the warehouse.","files":["src/deals/won.ts"],"moved":[{"id":"deal-won-at","moved":[{"from":"deals.won_at","to":"deals.closed_at"}],"values":"Every date is kept.","fix":"Read closed_at where you read won_at.","uses":[{"file":"custom/server/warehouse.ts","line":2,"text":"post(deal.won_at);"}]}],"checks":["custom/server/test/warehouse.test.ts"]}],"unrecorded":[]}}}
```

## SUGGESTION_HOLDS_DETAILS

Status: 422 · Surface: api, dashboard

When: a person who runs a business suggested one of its changes to Whisk, and a line the
suggestion would send, or a file's name, holds something of the business's own: the value of
one of its secrets, a Whisk token, a password in an address, an email address, a phone number,
or the business's name or one of its domains where the release does not use it. Nothing was sent.
`details.found` names each by file and line (no line for a file's name) and what it is, never
the value.

Fix: Take each one out of the change's files, reading it from a setting or a secret instead,
deploy, and suggest the change again.

```json
{"error":{"code":"SUGGESTION_HOLDS_DETAILS","message":"tell-the-warehouse cannot be suggested to Whisk: 2 of the lines it would send hold something of the business's own.","fix":"Take each one out of the change's files, reading it from a setting or a secret instead, deploy, and suggest the change again.","docs":"https://skill.whisk.run/errors/SUGGESTION_HOLDS_DETAILS","details":{"change":"tell-the-warehouse","found":[{"file":"custom/server/warehouse.ts","line":4,"what":"the value of the secret WAREHOUSE_KEY"},{"file":"custom/server/warehouse.ts","line":9,"what":"an email address"}]}}}
```

## DEMO_NOT_FOUND

Status: 404 · Surface: api, dashboard

When: a demo's link names a code nothing has. The link was mistyped or cut short, or the demo
was stopped or ended.

Fix: Ask the person who sent the link for a new one.

```json
{"error":{"code":"DEMO_NOT_FOUND","message":"Nothing is waiting for you at this link.","fix":"Ask the person who sent the link for a new one.","docs":"https://skill.whisk.run/errors/DEMO_NOT_FOUND","details":{}}}
```

## DEMO_WRONG_DOMAIN

Status: 403 · Surface: api, dashboard

When: a person signed in with an email outside the company's domain tried to take a copy of a
demo made for that company. Only someone with an email at `details.domain` can take one, so a
demo made for one company cannot be copied by another.

Fix: Sign out and sign in again with your email at the company's domain.

```json
{"error":{"code":"DEMO_WRONG_DOMAIN","message":"This demo can only be copied with an email at summit.example.","fix":"Sign out, then sign in with your summit.example email and open the link again.","docs":"https://skill.whisk.run/errors/DEMO_WRONG_DOMAIN","details":{"domain":"summit.example"}}}
```

## DEMO_COPY_RUNNING

Status: 409 · Surface: api, dashboard

When: someone asked for a copy of a demo into a business that already has a copy of the same demo
being made. One is made at a time; `details.copy` is the one already running.

Fix: Wait for that copy to finish on the demo's page, or choose another business.

```json
{"error":{"code":"DEMO_COPY_RUNNING","message":"A copy of ledger is already being made in Summit Builders.","fix":"Wait for it to finish on the demo's page, or choose another business.","docs":"https://skill.whisk.run/errors/DEMO_COPY_RUNNING","details":{"copy":"01JC4T2A9Q7N4ZK2X0DMB1VQ8H"}}}
```

## SHOWCASE_LOOK_ONLY

Status: 403 · Surface: api, auth

When: a visitor looking around the sample business from Whisk's homepage tried to change
something, or to open what only a signed-in person may (tokens, sign-in methods, exports). The
sample business reads only, and nobody is signed in.

Fix: Start a workspace of your own at https://whisk.run/start to build and change apps.

```json
{"error":{"code":"SHOWCASE_LOOK_ONLY","message":"This is a sample business to look around, so nothing in it can be changed.","fix":"Start a workspace of your own at https://whisk.run/start to build and change apps.","docs":"https://skill.whisk.run/errors/SHOWCASE_LOOK_ONLY","details":{"route":"POST /v1/orgs/{org}/apps/{app}/deploys"}}}
```

## ORG_SHOWCASE

Status: 404 · Surface: api

When: a person signed in opened the sample business from Whisk's homepage by its address,
without the homepage's link, and is not on its team. Anyone can look around it from the link.

Fix: Open https://auth.whisk.run/session/showcase to look around it.

```json
{"error":{"code":"ORG_SHOWCASE","message":"Summit Builders is Whisk's sample workspace, which anyone can look around from its own link.","fix":"Open https://auth.whisk.run/session/showcase to look around it.","docs":"https://skill.whisk.run/errors/ORG_SHOWCASE","details":{"url":"https://auth.whisk.run/session/showcase"}}}
```

## SHOWCASE_CLOSED

Status: 404 · Surface: auth

When: the homepage's link to look around a sample business was opened while none is offered, or
while so many people opened it in the last hour that it is closed for a while.

Fix: Try again later, or start a workspace of your own at https://whisk.run/start.

```json
{"error":{"code":"SHOWCASE_CLOSED","message":"There is no sample business to look around right now.","fix":"Try again later, or start a workspace of your own at https://whisk.run/start.","docs":"https://skill.whisk.run/errors/SHOWCASE_CLOSED","details":{}}}
```

## DEMO_PRICE_INVALID

Status: 400 · Surface: api, cli, dashboard

When: a demo was given a price Stripe cannot charge: below zero, above zero but under 50 cents
(Stripe's smallest charge), or over $999,999.99 one-off or $99,999.99 a month. `details.field`
names the price (`once_cents` or `monthly_cents`) and `details.cents` what was sent. A price of 0
or none is free.

Fix: Send the price in whole US cents within those bounds, or 0 for none.

```json
{"error":{"code":"DEMO_PRICE_INVALID","message":"A one-off price of 25 cents is under Stripe's smallest charge of 50 cents.","fix":"Send once_cents of at least 50, or 0 for no one-off price.","docs":"https://skill.whisk.run/errors/DEMO_PRICE_INVALID","details":{"field":"once_cents","cents":25}}}
```

## DEMO_NOT_PAID

Status: 409 · Surface: api, dashboard

When: something was asked of a copy of a priced demo that is still waiting on its payment, or
whose checkout ended unpaid. Nothing is made until Stripe confirms the payment; an ended checkout
made nothing, no business and no copy. `details.status` is `paying` or `expired`.

Fix: Pay on the checkout page (`details.checkout_url`) while it is open, or take the copy again
from the demo's link for a new one.

```json
{"error":{"code":"DEMO_NOT_PAID","message":"The copy of ledger has not been paid for.","fix":"Pay on the checkout page, or take the copy again from the demo's link.","docs":"https://skill.whisk.run/errors/DEMO_NOT_PAID","details":{"status":"expired"}}}
```

## APP_MOVE_RUNNING

Status: 409 · Surface: api, dashboard

When: someone asked to move an app to another business while a move of it is not finished: queued,
running, or failed and waiting to be retried or cancelled. An app moves once at a time;
`details.move` is the move already open.

Fix: Follow that move on the app's move page; retry it or cancel it there if it failed.

```json
{"error":{"code":"APP_MOVE_RUNNING","message":"Ledger is already moving.","fix":"Follow that move on the app's move page; retry it or cancel it there if it failed.","docs":"https://skill.whisk.run/errors/APP_MOVE_RUNNING","details":{"move":"01JC4T2A9Q7N4ZK2X0DMB1VQ8H"}}}
```

## APP_MOVE_FINISHED

Status: 409 · Surface: api, cli, dashboard

When: someone asked to retry or cancel a move that is over: done, so the app is in the other
business, or cancelled, so it stayed where it was. `details.status` says which.

Fix: Nothing to do: a done move's app is in the other business, and a cancelled one left the app
where it was. Start a new move if you want one.

```json
{"error":{"code":"APP_MOVE_FINISHED","message":"This move is done.","fix":"Nothing to do: a done move's app is in Demo, and a cancelled one left the app where it was. Start a new move if you want one.","docs":"https://skill.whisk.run/errors/APP_MOVE_FINISHED","details":{"move":"01JC4T2A9Q7N4ZK2X0DMB1VQ8H","status":"done"}}}
```

## DOCTOR_FAILED

Status: - · Surface: cli

When: `whisk doctor` found at least one error, or `whisk deploy` ran doctor first and it found
one. `details` carries the whole report: `errors`, `warnings` and `findings`, each finding with
its rule id, message, fix and, where it has one, the file and line. With `--json` the report is
inside this one error object, not printed beside it. The CLI exits 3.

Fix: Fix each finding with an error severity; `whisk doctor --fix` applies the ones that are
safe to apply. Then run `whisk doctor` again. `whisk deploy --force` pushes anyway, for when a
finding is wrong about this app.

```json
{"error":{"code":"DOCTOR_FAILED","message":"1 error(s) must be fixed before deploying.","fix":"Fix each finding (whisk doctor shows them; --fix applies the safe ones), or pass --force to push anyway.","docs":"https://skill.whisk.run/errors/DOCTOR_FAILED","details":{"errors":1,"warnings":0,"findings":[{"rule":"W001","severity":"error","message":"whisk.yaml is missing.","fix":"Run whisk init."}]}}}
```

## MANIFEST_INVALID

Status: 422 · Surface: api, git, cli

When: `whisk.yaml` does not parse, fails the schema for its version, or breaks a manifest rule.
`details.problems` lists every problem with a path so all can be fixed in one pass. A deploy
also fails with it when a `static` folder is not in the commit or holds no files (problem path
`/static/<i>/dir`): static folders are read from the commit, so build output such as `dist/`,
which is git-ignored, is not there.

Fix: Fix each problem listed; `whisk doctor` shows the same list locally with the schema
description of the field. `whisk schema` prints the schema.

```json
{"error":{"code":"MANIFEST_INVALID","message":"whisk.yaml has 2 problems.","fix":"Fix each listed problem and run whisk doctor. Problems: /functions/0: needs exactly one of cron or event; /webhooks/0/secret: STRIPE_WEBHOOK_SECRET is not listed under secrets.","docs":"https://skill.whisk.run/errors/MANIFEST_INVALID","details":{"problems":[{"path":"/functions/0","message":"needs exactly one of cron or event"},{"path":"/webhooks/0/secret","message":"STRIPE_WEBHOOK_SECRET is not listed under secrets"}]}}}
```

## MANIFEST_UNKNOWN_KEY

Status: 422 · Surface: api, git, cli

When: `whisk.yaml` contains a key the schema does not know. Usually a typo (`function:` for
`functions:`) or a key from a later conventions version.

Fix: Remove or rename the key; the message suggests the nearest known key. Keys from a newer
version need `whisk: <version>` and the platform to support it.

```json
{"error":{"code":"MANIFEST_UNKNOWN_KEY","message":"whisk.yaml has an unknown key function at the top level.","fix":"Rename function to functions, or remove it. Known keys at this level are listed in whisk schema.","docs":"https://skill.whisk.run/errors/MANIFEST_UNKNOWN_KEY","details":{"path":"/function","suggestion":"functions"}}}
```

## CONVENTIONS_VERSION_UNSUPPORTED

Status: 422 · Surface: api, git, cli

When: `whisk:` names a version this platform does not serve. Every published version is
supported forever, so this means a version that does not exist yet or a malformed value.

Fix: Set `whisk: 1`, the current version, or update the CLI with `whisk update` if the message
says the CLI is behind.

```json
{"error":{"code":"CONVENTIONS_VERSION_UNSUPPORTED","message":"whisk.yaml declares conventions version 3; this platform serves versions 1.","fix":"Set whisk: 1 in whisk.yaml.","docs":"https://skill.whisk.run/errors/CONVENTIONS_VERSION_UNSUPPORTED","details":{"declared":3,"supported":[1]}}}
```

## SECRET_IN_COMMIT

Status: 422 · Surface: git, cli

When: a pushed commit contains a value shaped like a secret (an API key, a private key, a
connection string with a password). The push is rejected before it is stored.

Fix: Remove the value from the file, declare a name for it under `secrets` in `whisk.yaml`, read
it from the environment, amend or rewrite the commit so the value is not in history, and ask a
human to set the value in the dashboard. Rotate the leaked value with the provider. When the
match is `generic-api-key` and the value is not a secret (a label, an id or a test value), the
fix says to end that line with a `gitleaks:allow` comment or allow it in `.gitleaks.toml`.

```json
{"error":{"code":"SECRET_IN_COMMIT","message":"A value that looks like a Stripe secret key is in src/config.ts line 12.","fix":"Remove the value, declare STRIPE_SECRET_KEY under secrets in whisk.yaml, read it from the environment, rewrite the commit, and ask an owner to set it at https://whisk.run/o/acme/secrets. Rotate the key in Stripe.","docs":"https://skill.whisk.run/errors/SECRET_IN_COMMIT","details":{"file":"src/config.ts","line":12,"rule":"stripe-secret","commit":"a1b2c3d"}}}
```

## SECRET_SHREDDED

Status: 410 · Surface: api

When: a secret of an org that has been shredded was asked for. Its data key was destroyed, so
nothing sealed under it can be opened by anyone.

Fix: Nothing can bring the value back. If the org is to run again, it is a new org with new
values.

```json
{"error":{"code":"SECRET_SHREDDED","message":"acme was shredded on 2026-11-07; its secrets cannot be read.","fix":"Nothing can bring the value back. If the org is to run again, it is a new org with new values.","docs":"https://skill.whisk.run/errors/SECRET_SHREDDED","details":{"org":"acme","shredded_at":"2026-11-07T00:00:00Z"}}}
```

## SECRET_UNSET

Status: 409 · Surface: api, deploy, cli

When: a deploy needs a declared secret that has no value yet. The deploy is `live` if the app
starts without it, otherwise it is blocked; the CLI prints a `NEEDS_HUMAN` block either way. A
`build.secrets` name with no value blocks the deploy before the build starts (`details.build`
is `true`), because the build cannot run without it.

When another app of the business already has its own value under a missing name,
`details.elsewhere` maps that name to those apps' slugs. A production deploy offers such a value
in its approval instead (`GRANT_NEEDED`, kind `secret`), so this mostly reaches previews.

`details.url` is where a person adds the values: for a production deploy its own page, where one
step adds every value and allows anything else it waits on; for a preview the app's Keys page.

Fix: Relay the names and the URL to the human. Nothing else is needed; the deploy goes on by
itself once the values are added. For a name in `details.elsewhere`, use the key the business already
has: run `whisk secrets share NAME --from <app>` (ask the person first if you are unsure), and
never ask for a new value.

```json
{"error":{"code":"SECRET_UNSET","message":"2 declared secrets have no value: XERO_CLIENT_SECRET, SLACK_WEBHOOK_URL.","fix":"XERO_CLIENT_SECRET is already set for crm in this business: run whisk secrets share XERO_CLIENT_SECRET --from crm to use the same key here rather than asking for a new one. Ask your person to add SLACK_WEBHOOK_URL at https://whisk.run/o/acme/apps/crm/deploys?approve=01J9Z. The deploy goes on by itself once they are added.","docs":"https://skill.whisk.run/errors/SECRET_UNSET","details":{"names":["XERO_CLIENT_SECRET","SLACK_WEBHOOK_URL"],"elsewhere":{"XERO_CLIENT_SECRET":["crm"]},"url":"https://whisk.run/o/acme/apps/crm/deploys?approve=01J9Z"}}}
```

## GRANT_NEEDED

Status: 409 · Surface: api, deploy, cli

When: a production deploy declares something only a person may allow, and no grant covers it
yet. One of four kinds: a `connection` whose address or recipe differs from
the granted one, or that names an operation not granted; a `secret` the business shares that
the app is not on the list of apps for, or a key with no value here that another app of the same
business already holds, whose approval makes that value the business's and lets this app read it
(`change` names the app, and the name is not in `details.unset_secrets`); `access` wider than the
app's live production deploy has: a new app under `calls`, a new webhook, a
route made public, a challenge dropped, CSRF turned off, or a change to `customer_identity`; or
`data`: in an app that follows one of Whisk's products as the business's own code, an update to
a later release whose migration, run first on a private copy of the live data, removed or
changed what people entered. The deploy is `blocked`; `details.grants` lists one entry per grant
needed, `{kind, name, environment, hash, recipe_changed, new_operations, change}`, where `change`
says in plain words what a `secret`, `access` or `data` entry would allow, and `details.url` the blocked
deploy's page, where an owner or admin allows every kind in one step, with any value the deploy
needs and an AI connection's spending limit. Each `data` entry is one change and all of them name
the same `hash`, the update's build, so one approval covers the update and the same build never
asks again; past 19 changes the last entry counts the rest, and the deploy's `rehearsal`
(`whisk deploys info`) lists every one. When the copy as the update left it is kept, the fix names
it and until when `whisk db query --database <copy>` reads it. Unset secrets the deploy also needs are named
in `details.unset_secrets`. A preview never waits for any of them.

Fix: Relay the message and the URL to the human and say what each entry would allow. Do not try
to grant or approve it yourself: only a person, freshly signed in, can. The deploy starts on its
own once it is approved. For `data` entries, say what the update does to the data people entered,
and when the fix names a kept copy, offer to show the person the rows it changes there with
`whisk db query --database` before they decide.

```json
{"error":{"code":"GRANT_NEEDED","message":"The connection erp needs a person to grant it before this deploy can go live.","fix":"Ask an owner or admin to allow erp at https://whisk.run/o/acme/apps/crm/deploys?approve=01J9Z: it takes one step there, signed in. Do not try to allow it yourself. The deploy starts when it is allowed.","docs":"https://skill.whisk.run/errors/GRANT_NEEDED","details":{"grants":[{"kind":"connection","name":"erp","environment":"production","recipe_changed":true,"new_operations":[{"name":"Read stock levels","method":"GET","path":"/stock/**"}]}],"unset_secrets":[],"url":"https://whisk.run/o/acme/apps/crm/deploys?approve=01J9Z"}}}
```

```json
{"error":{"code":"GRANT_NEEDED","message":"This deploy waits for an owner or admin to approve the use of the shared secret MAPS_KEY and wider access than the live app has (it may call the app billing; anyone may open /api/** without signing in).","fix":"Ask an owner or admin to approve it at https://whisk.run/o/acme/apps/crm/deploys?approve=01J9Z: it takes one tap there, signed in. Do not try to approve it yourself. The deploy starts when it is approved.","docs":"https://skill.whisk.run/errors/GRANT_NEEDED","details":{"grants":[{"kind":"secret","name":"MAPS_KEY","environment":"production","hash":"01J9Y","recipe_changed":false,"new_operations":[],"change":"It reads the business's shared secret MAPS_KEY, which crm is not on the list of apps for."},{"kind":"access","name":"calls:billing","environment":"production","hash":"9f2c…","recipe_changed":false,"new_operations":[],"change":"It may call the app billing."},{"kind":"access","name":"public:/api/**","environment":"production","hash":"9f2c…","recipe_changed":false,"new_operations":[],"change":"Anyone may open /api/** without signing in."}],"unset_secrets":[],"url":"https://whisk.run/o/acme/apps/crm/deploys?approve=01J9Z"}}}
```

```json
{"error":{"code":"GRANT_NEEDED","message":"This deploy waits for an owner or admin to approve what the update does to the data people entered (1 row of notes is removed; 2 rows of notes have a different value in body).","fix":"Ask an owner or admin to approve it at https://whisk.run/o/acme/apps/crm/deploys?approve=01J9Z: it takes one tap there, signed in. Do not try to approve it yourself. The deploy starts when it is approved. To look first, read the data as the update left it with whisk db query --database app_crm_restore_1762765200 until 2026-11-11T09:00:00Z.","docs":"https://skill.whisk.run/errors/GRANT_NEEDED","details":{"grants":[{"kind":"data","name":"rows:notes","environment":"production","hash":"sha256:4b1e…","recipe_changed":false,"new_operations":[],"change":"1 row of notes is removed."},{"kind":"data","name":"column:notes.body:changed","environment":"production","hash":"sha256:4b1e…","recipe_changed":false,"new_operations":[],"change":"2 rows of notes have a different value in body."}],"unset_secrets":[],"url":"https://whisk.run/o/acme/apps/crm/deploys?approve=01J9Z"}}}
```


## GRANT_OFFERED

Status: - · Surface: deploy

When: a preview starts without something a person can allow in one tap: a connection not granted
in previews, or a key the business already has that the preview does not get (off the app's list,
or still another app's own). The preview never waits; the deploy
carries this warning, with the names in `details.names` and the entries in
`details.grants_needed` (each `environment: previews`), and its `grants_needed` holds them.

Fix: Relay `details.url`, the deploy's approval link, to an owner or admin: one tap there allows
it and starts the preview again with it. Never ask them to paste
a key the business already has.

```json
{"error":{"code":"GRANT_OFFERED","message":"The preview started without MAPS_KEY, erp, which a person can allow crm's previews in one tap.","fix":"Relay https://whisk.run/o/acme/apps/crm/deploys?approve=01J9 to an owner or admin: one tap there allows it and starts the preview again with it. Never ask them to paste a key the business already has.","docs":"https://skill.whisk.run/errors/GRANT_OFFERED","details":{"names":["MAPS_KEY","erp"],"url":"https://whisk.run/o/acme/apps/crm/deploys?approve=01J9"}}}
```
## PREVIEW_LIVE_PAYMENT_KEY

Status: - · Surface: container (a line in the preview's logs)

When: a preview started with a live Stripe key (`sk_live_` or `rk_live_`), so payments its
untested code makes are real. Previews receive what production does; the line names the secret,
never its value, and comes at each start of the preview.

Fix: Set a Stripe test key (`sk_test_`) under a name of its own and have the app use it when
`WHISK_ENV` starts with `preview:`.

```json
{"error":{"code":"PREVIEW_LIVE_PAYMENT_KEY","message":"The preview pr-7 started with a live Stripe key in STRIPE_SECRET_KEY, so payments it makes are real.","fix":"Set a Stripe test key under a name of its own and have the app use it when WHISK_ENV starts with preview:.","docs":"https://skill.whisk.run/errors/PREVIEW_LIVE_PAYMENT_KEY"}}
```

## SECRET_HELD

Status: - · Surface: deploy

When: the deploy's manifest names a secret Whisk put on hold because its value is a key for an
AI model. The app starts without it and the deploy
carries this warning with the names in `details.names` and the providers in
`details.providers`. Nothing is wrong: AI keys now live in an AI connection with a spend cap.

Fix: Move the key from `secrets` to a connection with `ai:` that
reads it as `secret.NAME`, talk the spend cap through with the human before you set it, and
push. The value stays as it is; nobody sets it again.

```json
{"error":{"code":"SECRET_HELD","message":"crm started without OPENAI_API_KEY: it is an OpenAI key, which Whisk now keeps in an AI connection with a spend cap.","fix":"Move OPENAI_API_KEY from secrets to a connection with ai: that reads secret.OPENAI_API_KEY, agree the spend cap with the human, and push. The value stays as it is.","docs":"https://skill.whisk.run/errors/SECRET_HELD","details":{"names":["OPENAI_API_KEY"],"providers":["OpenAI"]}}}
```

## SECRET_NOT_GRANTED

Status: - · Surface: deploy

When: no longer sent. A preview that starts without a business secret its app is not on the list
of carries `GRANT_OFFERED` instead, with the same one-tap approval a production deploy waits on.
A client that reads this code reads `GRANT_OFFERED` too.

`details.url` opened that one key on the business's Keys page when one secret was named
(`?key=NAME`), else the Keys page.

Fix: Relay the preview deploy's `GRANT_OFFERED` link.

```json
{"error":{"code":"SECRET_NOT_GRANTED","message":"The preview started without the shared secret MAPS_KEY: crm is not on the list of apps the business shares it with.","fix":"If crm should use it, deploy to production and relay the approval link of the deploy that waits for it: one tap there adds crm to its apps (https://whisk.run/o/acme/keys?key=MAPS_KEY).","docs":"https://skill.whisk.run/errors/SECRET_NOT_GRANTED","details":{"names":["MAPS_KEY"],"url":"https://whisk.run/o/acme/keys?key=MAPS_KEY"}}}
```

## SECRET_PROPOSALS_OFF

Status: 403 · Surface: api

When: an app asks for or withdraws a secret of its own while its running deploy's `whisk.yaml`
does not say `propose_secrets: true`.

Fix: Add `propose_secrets: true` to whisk.yaml and deploy, or declare the name under `secrets`
instead.

```json
{"error":{"code":"SECRET_PROPOSALS_OFF","message":"This deploy of reports does not ask for secrets of its own.","fix":"Add propose_secrets: true to whisk.yaml and deploy, or declare SALES_DATABASE_URL under secrets.","docs":"https://skill.whisk.run/errors/SECRET_PROPOSALS_OFF","details":{"secret":"SALES_DATABASE_URL"}}}
```

## SECRET_PROPOSAL_INVALID

Status: 400 · Surface: api

When: a secret an app asks for has a name that is not capital letters, digits and `_`, a name
Whisk sets itself, no label or one over 80 characters, or is a key a connection's recipe reads,
which the broker keeps from the app. `details.problems` names each one.

Fix: Correct each problem listed and ask for the secret again.

```json
{"error":{"code":"SECRET_PROPOSAL_INVALID","message":"The secret WHISK_KEY has 1 problem(s): /name: WHISK_KEY begins with WHISK_, which is reserved for the platform.","fix":"Correct each problem listed and ask for WHISK_KEY again.","docs":"https://skill.whisk.run/errors/SECRET_PROPOSAL_INVALID","details":{"secret":"WHISK_KEY","problems":[{"path":"/name","message":"WHISK_KEY begins with WHISK_, which is reserved for the platform","code":"MANIFEST_INVALID"}]}}}
```

## SECRET_DECLARED

Status: 409 · Surface: api

When: an app asks for a secret its running `whisk.yaml` already declares under `secrets`, so it
already receives it.

Fix: Read it from the environment as it is, or ask for it under another name.

```json
{"error":{"code":"SECRET_DECLARED","message":"SALES_DATABASE_URL is under secrets in whisk.yaml, so the app already receives it.","fix":"Read SALES_DATABASE_URL from the environment, or ask for it under another name.","docs":"https://skill.whisk.run/errors/SECRET_DECLARED","details":{"secret":"SALES_DATABASE_URL"}}}
```

## SECRET_PROPOSALS_FULL

Status: 409 · Surface: api

When: an app already asks for 50 secrets of its own and asks for another name.

Fix: Withdraw a secret the app no longer uses, then ask for the new one.

```json
{"error":{"code":"SECRET_PROPOSALS_FULL","message":"reports already asks for 50 secrets of its own.","fix":"Withdraw one it no longer uses, then ask for SALES_DATABASE_URL again.","docs":"https://skill.whisk.run/errors/SECRET_PROPOSALS_FULL","details":{"secret":"SALES_DATABASE_URL","most":50}}}
```

## SECRET_PROPOSAL_FROM_PREVIEW

Status: 403 · Surface: api

When: a preview asks for or withdraws a secret. Only the live production version changes what
the app receives.

Fix: Ask for or withdraw it from production. Previews receive it once it is set.

```json
{"error":{"code":"SECRET_PROPOSAL_FROM_PREVIEW","message":"A preview cannot ask for or withdraw the secret SALES_DATABASE_URL.","fix":"Ask for or withdraw it from the app's production deploy.","docs":"https://skill.whisk.run/errors/SECRET_PROPOSAL_FROM_PREVIEW","details":{"secret":"SALES_DATABASE_URL"}}}
```

## SECRET_PROPOSAL_UNKNOWN

Status: 404 · Surface: api

When: an app reads or withdraws a secret it never asked for.

Fix: List the secrets it asked for at `WHISK_PROPOSED_SECRETS_URL`, or ask for this one first.

```json
{"error":{"code":"SECRET_PROPOSAL_UNKNOWN","message":"reports has not asked for a secret named SALES_DATABASE_URL.","fix":"List the secrets it asked for, or ask for SALES_DATABASE_URL first.","docs":"https://skill.whisk.run/errors/SECRET_PROPOSAL_UNKNOWN","details":{"secret":"SALES_DATABASE_URL"}}}
```

## CONFIRMATION_NEEDED

Status: 403 · Surface: api

When: a person asked for something that needs a confirmed session,
such as granting or resuming a connection, and in the last 2 hours they were neither checked by
an emailed code, a company sign-in whose provider reported re-checking them (auth_time) or a
passkey, nor made another decision that needed a confirmed session. A password alone does not
confirm. `details.sign_in` is the link that confirms the
session the person already has and comes back to the page that asked.

Fix: Confirm at the link with your passkey, an emailed code or your company sign-in, then repeat
the action within 2 hours.

```json
{"error":{"code":"CONFIRMATION_NEEDED","message":"Confirm it's you to do this.","fix":"Confirm at https://auth.whisk.run/session/confirm?return=https%3A%2F%2Fwhisk.run%2Fo%2Facme%2Fapps%2Fcrm%2Fconnections with your passkey, an emailed code or your company sign-in, then repeat this within 2 hours. A password does not confirm.","docs":"https://skill.whisk.run/errors/CONFIRMATION_NEEDED","details":{"sign_in":"https://auth.whisk.run/session/confirm?return=https%3A%2F%2Fwhisk.run%2Fo%2Facme%2Fapps%2Fcrm%2Fconnections"}}}
```

## CONNECTION_CALLER_UNKNOWN

Status: 401 · Surface: container

When: the broker could not tell which app made a call: no service token, a token the platform
does not know, or a call from an address that is not one of that app's containers.

Fix: Send the app's own `WHISK_SERVICE_TOKEN` in the `Whisk-Service-Token` header, from the
app's own code, to the address in `WHISK_CONNECTION_<NAME>_URL`.

```json
{"error":{"code":"CONNECTION_CALLER_UNKNOWN","message":"The broker could not tell which app made this call.","fix":"Send WHISK_SERVICE_TOKEN in the Whisk-Service-Token header.","docs":"https://skill.whisk.run/errors/CONNECTION_CALLER_UNKNOWN","details":{}}}
```

## CONNECTION_UNKNOWN

Status: 404 · Surface: container

When: a call names a connection the running deploy's `whisk.yaml` does not declare and the app
has not proposed, or an app reads or withdraws a connection it never proposed.

Fix: Declare the connection under `connections` and deploy, or call one the app declares
(`WHISK_CONNECTION_<NAME>_URL` holds each address).

```json
{"error":{"code":"CONNECTION_UNKNOWN","message":"This app declares no connection named billing.","fix":"Declare billing under connections in whisk.yaml and deploy.","docs":"https://skill.whisk.run/errors/CONNECTION_UNKNOWN","details":{"connection":"billing"}}}
```

## CONNECTION_PROPOSALS_OFF

Status: 403 · Surface: api

When: an app proposes or withdraws a connection while its running deploy's `whisk.yaml` does not
say `propose_connections: true`.

Fix: Add `propose_connections: true` to whisk.yaml and deploy, or declare the connection under
`connections` instead.

```json
{"error":{"code":"CONNECTION_PROPOSALS_OFF","message":"This deploy of reports does not add connections of its own.","fix":"Add propose_connections: true to whisk.yaml and deploy, or declare stripe under connections.","docs":"https://skill.whisk.run/errors/CONNECTION_PROPOSALS_OFF","details":{"connection":"stripe"}}}
```

## CONNECTION_PROPOSAL_INVALID

Status: 400 · Surface: api

When: a connection an app proposes breaks a rule a declared connection keeps: its name, an
address that is not absolute or carries a query or credentials, a recipe that does not parse, an
operation with no name, or a key the app already receives under `secrets`. `details.problems`
names each one by its JSON pointer in the proposal.

Fix: Correct each problem listed and propose the connection again.

```json
{"error":{"code":"CONNECTION_PROPOSAL_INVALID","message":"The connection stripe has 1 problem(s): /url: no query or fragment; put fixed query values under auth.query.","fix":"Correct each problem listed and propose stripe again.","docs":"https://skill.whisk.run/errors/CONNECTION_PROPOSAL_INVALID","details":{"connection":"stripe","problems":[{"path":"/url","message":"no query or fragment; put fixed query values under auth.query","code":"MANIFEST_INVALID"}]}}}
```

## CONNECTION_DECLARED

Status: 409 · Surface: api

When: an app proposes a connection under a name its running `whisk.yaml` declares. The declared
connection is the one the app uses.

Fix: Propose it under another name, or change the declared connection in whisk.yaml and deploy.

```json
{"error":{"code":"CONNECTION_DECLARED","message":"erp is declared in whisk.yaml, so the app cannot propose it.","fix":"Propose it under another name, or change erp in whisk.yaml and deploy.","docs":"https://skill.whisk.run/errors/CONNECTION_DECLARED","details":{"connection":"erp"}}}
```

## CONNECTION_PROPOSALS_FULL

Status: 409 · Surface: api

When: an app already has 50 connections of its own and proposes another name.

Fix: Withdraw a connection the app no longer uses, then propose the new one.

```json
{"error":{"code":"CONNECTION_PROPOSALS_FULL","message":"reports already has 50 connections of its own.","fix":"Withdraw one it no longer uses with DELETE on its proposed-connections address, then propose stripe again.","docs":"https://skill.whisk.run/errors/CONNECTION_PROPOSALS_FULL","details":{"connection":"stripe","most":50}}}
```

## CONNECTION_PROPOSAL_FROM_PREVIEW

Status: 403 · Surface: api

When: a preview proposes or withdraws a connection. Only the live production version changes
what the app connects to, since a preview runs code nobody approved for production.

Fix: Propose or withdraw it from production. A preview calls a connection once a person allows
previews on the Keys tab.

```json
{"error":{"code":"CONNECTION_PROPOSAL_FROM_PREVIEW","message":"A preview cannot propose the connection stripe.","fix":"Propose it from the app's production deploy.","docs":"https://skill.whisk.run/errors/CONNECTION_PROPOSAL_FROM_PREVIEW","details":{"connection":"stripe"}}}
```

## CONNECTION_CALL_INVALID

Status: 400 · Surface: api

When: a one-off call through a connection (`whisk connections call`, `call_connection`) names a
method a connection does not use, a path that does not start with `/` or carries a query or
fragment, a body on a GET, a body over 1 MiB, or a header Whisk sets itself, such as
`Authorization`. `details.field` names which.

Fix: Send a method, a path that starts with / below the connection's address, the query without
its ?, and only the headers the outside system asks for.

```json
{"error":{"code":"CONNECTION_CALL_INVALID","message":"Authorization is set by Whisk, never by the call: the connection signs the call itself.","fix":"Send a method, a path that starts with / below the connection's address, the query without its ?, and only the headers the outside system asks for.","docs":"https://skill.whisk.run/errors/CONNECTION_CALL_INVALID","details":{"field":"headers"}}}
```

## CONNECTION_CALL_NOT_LIVE

Status: 409 · Surface: api

When: a one-off call through a connection names an app with no live production version. A call
is made as the live version, under its grant.

Fix: Deploy the app, then call again.

```json
{"error":{"code":"CONNECTION_CALL_NOT_LIVE","message":"crm has no live production deploy to make the call as.","fix":"Deploy the app, then call again: a call is made as the live version, under its grant.","docs":"https://skill.whisk.run/errors/CONNECTION_CALL_NOT_LIVE","details":{"app":"crm"}}}
```

## CONNECTION_NOT_GRANTED

Status: 403 · Surface: container

When: the call's method and path match no operation a person granted for this environment, the
connection has no grant for it (a preview with no previews grant), or the running code's address
or recipe is not the granted one. Nothing was sent to the outside system.

Fix: If the app needs this operation, add it under the connection's `operations` and deploy; a
person then grants it. Do not work around the broker.

```json
{"error":{"code":"CONNECTION_NOT_GRANTED","message":"GET /payroll is not an operation granted on erp.","fix":"Add the operation to erp in whisk.yaml and deploy; an owner or admin then grants it.","docs":"https://skill.whisk.run/errors/CONNECTION_NOT_GRANTED","details":{"connection":"erp","method":"GET","path":"/payroll","environment":"production"}}}
```

## CONNECTION_REQUEST_AMBIGUOUS

Status: 400 · Surface: container

When: the call could be read differently by the broker and the outside system, so it is refused
before it is checked against the grant: a dot segment in any spelling (`..;` included), `;` path
parameters, an empty segment, an encoded `/` or `\`, a control character, a method other than
GET, HEAD, POST, PUT, PATCH, DELETE or OPTIONS, or a header or query key that overrides the method
or path (`X-HTTP-Method-Override`, `X-Original-URL`, `Forwarded`, `_method`, ...). Nothing was
sent.

Fix: Send the call with a plain path and its real method, and no override header or key.

```json
{"error":{"code":"CONNECTION_REQUEST_AMBIGUOUS","message":"The broker will not send this call: the call sets X-Http-Method-Override, which overrides the method or path.","fix":"Send the call with a plain path and its real method, and no override header or key.","docs":"https://skill.whisk.run/errors/CONNECTION_REQUEST_AMBIGUOUS","details":{"connection":"erp","method":"POST","path":"/orders"}}}
```

## CONNECTION_BODY_UNPLACEABLE

Status: 400 · Surface: container

When: the connection's recipe places values into each call's JSON body (`auth.body`), and this
call's body is not one JSON document, or has no value at a pointer the recipe fills in. Or the
recipe matches operations on the body, and this call's body is not one JSON document that every
reader takes the same way: it is not valid JSON in UTF-8, or names twice a key an operation
matches on. Nothing was sent.

Fix: Send a JSON body with a placeholder (any value) at every pointer under the connection's
`auth.body`; the broker replaces it.

```json
{"error":{"code":"CONNECTION_BODY_UNPLACEABLE","message":"The broker will not send this call: the body has no value at /params/args/2 for the broker to replace.","fix":"Send a JSON body with a placeholder at every pointer under the connection's auth.body; the broker replaces it.","docs":"https://skill.whisk.run/errors/CONNECTION_BODY_UNPLACEABLE","details":{"connection":"odoo"}}}
```

## CONNECTION_BUSY

Status: 429 · Surface: container

When: the broker is already carrying as many calls for this business at once as it takes (32),
or as many as it takes for everyone (256). Calls that wait on a slow outside system hold their
place until they end. Nothing was sent. `Retry-After` is 1.

Fix: Retry after a second, and make fewer calls at once to slow outside systems.

```json
{"error":{"code":"CONNECTION_BUSY","message":"The broker is carrying as many calls for this business as it takes at once.","fix":"Retry after a second, and make fewer calls at once to slow outside systems.","docs":"https://skill.whisk.run/errors/CONNECTION_BUSY","details":{"connection":"erp","retry_after":1}}}
```

## CONNECTION_PAUSED

Status: 403 · Surface: container

When: someone paused the connection. Nothing was sent.

Fix: Tell the human; an owner or admin resumes it on the app's connections page when they are
ready. Do not retry in a loop.

```json
{"error":{"code":"CONNECTION_PAUSED","message":"The connection erp is paused.","fix":"Ask an owner or admin to resume erp at https://whisk.run/o/acme/apps/crm/connections.","docs":"https://skill.whisk.run/errors/CONNECTION_PAUSED","details":{"connection":"erp"}}}
```

## CONNECTION_REVOKED

Status: 403 · Surface: container

When: a person revoked the connection and its keys were deleted. Nothing was sent.

Fix: Tell the human. Using it again needs its keys set and a new grant.

```json
{"error":{"code":"CONNECTION_REVOKED","message":"The connection erp was revoked.","fix":"Ask an owner or admin whether erp should be set up again.","docs":"https://skill.whisk.run/errors/CONNECTION_REVOKED","details":{"connection":"erp"}}}
```

## CONNECTION_LIMIT

Status: 429 · Surface: container

When: the call would go over the connection's calls a minute or a day. `Retry-After` and
`details.retry_after` give the seconds until the window resets.

Fix: Wait and retry after `retry_after` seconds. If the app needs more calls than the limit
allows, raise it with `whisk connections limit NAME --calls-per-minute <calls>` or
`--calls-per-day <calls>`, keeping it below what the outside system itself allows; it holds from
the next call.

```json
{"error":{"code":"CONNECTION_LIMIT","message":"The connection erp reached its limit of calls a minute.","fix":"Wait and retry after retry_after seconds. If the app needs more calls than the limit allows, raise it with whisk connections limit NAME --calls-per-minute <calls> or --calls-per-day <calls>, keeping it below what the outside system itself allows; it holds from the next call.","docs":"https://skill.whisk.run/errors/CONNECTION_LIMIT","details":{"connection":"erp","window":"minute","retry_after":17}}}
```

## AI_SPEND_CAP

Status: 429 · Surface: container

When: the app has spent its AI connection's spend cap for the window `details.window` names
(`day`, `week`, `month` or `total`). Its calls to the model stop
until the window ends: `Retry-After` and `details.retry_after` give the seconds, and a `total`
cap has none. The business's owners, admins and developers were emailed.

Fix: Show the human a plain message that the AI feature is paused until the window ends. Do not
retry before `retry_after`. If they want a higher limit, they raise it on the app's page, or you
run `whisk connections limit NAME --per-month <dollars>` with the amount they choose; calls go
on at once.

```json
{"error":{"code":"AI_SPEND_CAP","message":"crm has spent its US$50.00 monthly cap on openai.","fix":"Show the human the AI feature is paused until the month ends. If they want a higher limit, they raise it on the app's page, or you run whisk connections limit NAME --per-month <dollars> with the amount they choose; calls go on at once.","docs":"https://skill.whisk.run/errors/AI_SPEND_CAP","details":{"connection":"openai","window":"month","cap":50,"spent":50.02,"retry_after":1209600}}}
```

## AI_COST_UNREADABLE

Status: 409 · Surface: container

When: a success answer from the AI connection named none of its cost parts, so Whisk could not
count it against the spend cap. The connection's calls from this
deploy stop; `details.operation` names the call. A stream that never asks the provider for usage
is the usual cause.

Fix: Make the answer carry its usage (for OpenAI streams, send `stream_options: {include_usage:
true}`), or add the pointer where it carries it to `ai.cost`, or list a call that costs nothing
under `ai.free`, then push. The next deploy counts again.

```json
{"error":{"code":"AI_COST_UNREADABLE","message":"An answer from openai to Write replies named none of its cost parts, so this deploy's calls to it are stopped.","fix":"Make the answer carry its usage (for an OpenAI stream send stream_options: {include_usage: true}), or point ai.cost at it, then push.","docs":"https://skill.whisk.run/errors/AI_COST_UNREADABLE","details":{"connection":"openai","operation":"Write replies"}}}
```

## CONNECTION_SECRET_UNSET

Status: 409 · Surface: container

When: a key the connection's recipe reads has no value.

Fix: Ask an owner or admin to set it on the app's Keys page (`whisk secrets link NAME`).

```json
{"error":{"code":"CONNECTION_SECRET_UNSET","message":"ERP_KEY, which erp signs with, has no value.","fix":"Ask an owner or admin to set ERP_KEY.","docs":"https://skill.whisk.run/errors/CONNECTION_SECRET_UNSET","details":{"connection":"erp","name":"ERP_KEY"}}}
```

## CONNECTION_TOKEN_FAILED

Status: 502 · Surface: container

When: the connection's token step did not return a token: the endpoint refused, answered
without the token at the named field, or could not be reached; or renewing a person's sign-in
failed in a way that is not the system refusing it (a timeout, a 5xx). `details.status` is its
status; its body is never passed on.

Fix: Check the token step in whisk.yaml against the system's documentation, and ask the human
whether the keys it sends are right.

```json
{"error":{"code":"CONNECTION_TOKEN_FAILED","message":"The token endpoint for erp answered 401.","fix":"Check the token step and ask the human whether ERP_ID and ERP_SECRET are right.","docs":"https://skill.whisk.run/errors/CONNECTION_TOKEN_FAILED","details":{"connection":"erp","status":401}}}
```

## CONNECTION_SIGN_IN_NEEDED

Status: 409 · Surface: container

When: the connection signs in to the outside system (`auth.sign_in`) and nobody has signed in
for this environment yet, or the system stopped accepting the sign-in (someone disconnected the
app at the system, or it went unused too long). Nothing was sent. `details.url` is the app's
Keys tab, where an owner or admin signs in; `details.state` is `needed` or `lapsed`.

Fix: Ask an owner or admin to open the link and press "Sign in", then retry. The app keeps
running meanwhile; only calls through this connection wait.

```json
{"error":{"code":"CONNECTION_SIGN_IN_NEEDED","message":"Nobody has signed in to Xero for the connection xero in production yet.","fix":"Ask an owner or admin to sign in at https://whisk.run/o/acme/apps/payroll/secrets, then retry.","docs":"https://skill.whisk.run/errors/CONNECTION_SIGN_IN_NEEDED","details":{"connection":"xero","environment":"production","state":"needed","url":"https://whisk.run/o/acme/apps/payroll/secrets"}}}
```

## CONNECTION_UPSTREAM

Status: 502 · Surface: container

When: the broker could not reach the outside system: the name does not resolve, it resolves to
a private address, the port is not 443, TLS failed, or it did not answer within 60 seconds.

Fix: Check the connection's `url`. If it is right, the outside system is down; retry later.

```json
{"error":{"code":"CONNECTION_UPSTREAM","message":"api.example-erp.com could not be reached: timed out.","fix":"Check erp's url; retry later if it is right.","docs":"https://skill.whisk.run/errors/CONNECTION_UPSTREAM","details":{"connection":"erp","host":"api.example-erp.com","reason":"timeout"}}}
```

## CONNECTION_UNCONFIRMED

Status: 503 · Surface: container

When: the broker could not confirm with the platform that the call is still allowed, so it
refused it rather than risk a call nobody permits. Nothing was sent.

Fix: Retry shortly. It clears when the platform answers again.

```json
{"error":{"code":"CONNECTION_UNCONFIRMED","message":"The broker could not confirm erp is still granted.","fix":"Retry in a few seconds.","docs":"https://skill.whisk.run/errors/CONNECTION_UNCONFIRMED","details":{"connection":"erp"}}}
```

## SECRET_SHARED_EXISTS

Status: 409 · Surface: api, cli, dashboard

When: an app's secret was to be shared with every app of the business, but the business already
has a shared secret of that name with its own value, which sharing would replace.

Fix: Keep both: the app reads its own value and the other apps the shared one. To have every app
use one value, delete the one that should not win and share or set the other.

```json
{"error":{"code":"SECRET_SHARED_EXISTS","message":"acme already has a shared XERO_CLIENT_SECRET with its own value.","fix":"Apps that name XERO_CLIENT_SECRET without their own value already read the shared one. To use crm's value everywhere instead, delete the shared one at https://whisk.run/o/acme/keys and share again.","docs":"https://skill.whisk.run/errors/SECRET_SHARED_EXISTS","details":{"name":"XERO_CLIENT_SECRET","app":"crm"}}}
```

## SECRET_TOO_SHORT

Status: 422 · Surface: api, cli

When: a value under 8 characters was set, from the dashboard or the API. Short values cannot be
scrubbed from logs reliably, so the platform refuses them.

Fix: Use the real value; if the real value is genuinely short, put it in `env` instead because
it is not being treated as a secret.

```json
{"error":{"code":"SECRET_TOO_SHORT","message":"Values must be at least 8 characters so they can be scrubbed from logs.","fix":"Set the full value. If it is genuinely short and not sensitive, declare it under env in whisk.yaml instead.","docs":"https://skill.whisk.run/errors/SECRET_TOO_SHORT","details":{"name":"REGION_CODE","minimum":8}}}
```

## BUILD_FAILED

Status: - · Surface: deploy, cli

When: the image build exited non-zero. The last 200 lines of build output are in
`details.log` and the CLI prints the last 40.

Fix: Read the log excerpt. Typical causes: a dependency install failed, a compile error, a
Dockerfile step failed, a build-time secret is missing from `build.secrets`, or a step ran
`setcap`, which Whisk's builds cannot do (the app listens on `PORT` and needs no added
capabilities, so remove it). Fix and redeploy.

```json
{"error":{"code":"BUILD_FAILED","message":"The build failed at step 5 of 9 (npm ci).","fix":"Read the log excerpt, fix the cause, and run whisk deploy again. The previous deploy is still live.","docs":"https://skill.whisk.run/errors/BUILD_FAILED","details":{"build_id":"01J9","step":"npm ci","exit_code":1,"log":["npm ERR! code E404","npm ERR! 404 Not Found - GET https://registry.npmjs.org/left-padd"]}}}
```

## SECRET_IN_IMAGE

Status: - · Surface: deploy, cli

When: the built image, or one of the manifest's static folders, holds the value of one of the
app's secrets: a build secret a step wrote into a file, or a value pasted into code or a
committed file. Whisk looks for every distinctive secret value before the image is stored, so
the build stopped and nothing was pushed; the previous deploy is still live.
`details.secrets` names the secrets and `details.files` each file (`{secret, path, browser}`);
`browser: true` means the file is sent to browsers, where anyone who opens the app could read
it. The value itself is never shown.

Fix: Read the secret from the environment on the server at run time, never in code sent to the
browser or written into the image (a build secret is for the build's own steps). If the value is
in the repository, remove it and set a new value for the secret, because the old one stays in the
history. A value that is meant to be public takes a public name, such as `NEXT_PUBLIC_` or
`VITE_`.

```json
{"error":{"code":"SECRET_IN_IMAGE","message":"The value of STRIPE_KEY is in /app/dist/assets/index-a1.js, a file sent to browsers, so anyone who opens the app could read it. The build was stopped before the image was stored.","fix":"Read the secret from the environment on the server at run time, never in code sent to the browser or written into the image (a build secret is for the build's own steps). If the value is in the repository, remove it and set a new value for the secret, because the old one stays in the history. A value that is meant to be public takes a public name, such as NEXT_PUBLIC_ or VITE_.","docs":"https://skill.whisk.run/errors/SECRET_IN_IMAGE","details":{"build_id":"01J9","fault":"app","secrets":["STRIPE_KEY"],"files":[{"secret":"STRIPE_KEY","path":"/app/dist/assets/index-a1.js","browser":true}]}}}
```

## FILE_CAPABILITY_IN_IMAGE

Status: - · Surface: deploy, cli

When: the built image holds a program the app runs (its runtime, such as node or python, its
shell, or a program its ENTRYPOINT, CMD, `migrate` or a worker's command names) that carries a
file capability, usually from a Dockerfile step running `setcap`. Whisk runs apps and migrations
with no added capabilities, so Linux would refuse to start that program with "Operation not
permitted". The build stopped before the image was stored; the previous deploy is still live.
`details.files` names each program and its capabilities (`{path, capabilities}`). A program the
app never runs is left alone.

Fix: Remove the `setcap` step from the Dockerfile and deploy again. The app listens on `PORT`
(8080), which needs no capability; nothing an app does on Whisk needs one.

```json
{"error":{"code":"FILE_CAPABILITY_IN_IMAGE","message":"/usr/local/bin/node carries the file capability cap_net_bind_service (set by setcap in the Dockerfile), and Whisk runs apps and migrations with no added capabilities, so Linux would refuse to start it with \"Operation not permitted\". The build was stopped before the image was stored.","fix":"Remove the setcap step from the Dockerfile and deploy again. The app listens on PORT (8080), which needs no capability; nothing an app does on Whisk needs one.","docs":"https://skill.whisk.run/errors/FILE_CAPABILITY_IN_IMAGE","details":{"build_id":"01J9","fault":"app","files":[{"path":"/usr/local/bin/node","capabilities":["cap_net_bind_service"]}]}}}
```

## SOURCE_MAPS_PUBLISHED

Status: - · Surface: deploy (a warning), cli

When: the deploy went live, but it sends source maps to browsers: `.js.map` or `.css.map` files
in a static folder or in a folder of the image that build tools write browser files into. Anyone
can read the app's original source code from them, comments included. It is a warning on the
deploy (`warnings`), not a failure. `details.count` is how many, `details.files` up to five.

Fix: Turn browser source maps off for production builds (Vite: `build.sourcemap: false`;
Next.js: `productionBrowserSourceMaps: false`; esbuild: no `--sourcemap`), or send them to your
error tracker instead of serving them, then deploy again.

```json
{"error":{"code":"SOURCE_MAPS_PUBLISHED","message":"The app sends source maps to browsers (3, such as /app/dist/assets/index-a1.js.map), so anyone can read its original source code.","fix":"Turn browser source maps off for production builds (Vite: build.sourcemap false; Next.js: productionBrowserSourceMaps false; esbuild: no --sourcemap), or send them to your error tracker instead of serving them, then deploy again.","details":{"count":3,"files":["/app/dist/assets/index-a1.js.map"]},"docs":"https://skill.whisk.run/errors/SOURCE_MAPS_PUBLISHED"}}
```

## BUILD_TIMEOUT

Status: - · Surface: deploy, cli

When: the build ran past 20 minutes.

Fix: Make the build smaller: a lockfile so installs are cached, a multi-stage Dockerfile, no
tests in the build. Check for a step waiting on input.

```json
{"error":{"code":"BUILD_TIMEOUT","message":"The build was stopped after 20 minutes.","fix":"Add a lockfile so dependency installs cache, move tests out of the build, and check that no step waits for input. Redeploy.","docs":"https://skill.whisk.run/errors/BUILD_TIMEOUT","details":{"build_id":"01J9","limit_seconds":1200}}}
```

## IMAGE_PULL_FAILED

Status: - · Surface: deploy

When: the built image could not be made ready to run. A platform fault, not the app's: a deploy
that meets it fails as `PLATFORM_DEPLOY_FAILED` with this code as `details.cause_code`.

Fix: Retry `whisk deploy`. If it keeps failing, check `https://whisk.run/status`.

```json
{"error":{"code":"IMAGE_PULL_FAILED","message":"The built image could not be made ready to run.","fix":"Run whisk deploy again. If it keeps failing, see https://whisk.run/status.","docs":"https://skill.whisk.run/errors/IMAGE_PULL_FAILED","details":{}}}
```

## HEALTH_CHECK_FAILED

Status: - · Surface: deploy, cli

When: the new container kept running but did not answer 200 on `health.path` within
`health.timeout` seconds, or less for an update that holds the app's requests while it switches,
so the version that was live answers them within the minute the edge holds a request. The previous
deploy stays live and the new container is stopped. `details.log` has the container's last 200
lines, `details.path` the path, `details.timeout_seconds` the limit it had and
`details.last_status` the last HTTP status it answered (0 when nothing answered). A container that
exited instead is `CONTAINER_CRASHED`.

Fix: Read the log. Typical causes: not listening on `PORT` (8080) on all interfaces, the health
route missing or answering non-200, a crash at start, a slow start beyond the timeout. Run the
app locally with `whisk dev` and fetch the health path.

```json
{"error":{"code":"HEALTH_CHECK_FAILED","message":"GET /health did not answer 200 within 90 seconds; nothing answered.","fix":"Check the app listens on PORT (8080) on 0.0.0.0 and that GET /health returns 200. The log excerpt shows the last lines before the timeout. Redeploy after fixing.","docs":"https://skill.whisk.run/errors/HEALTH_CHECK_FAILED","details":{"path":"/health","timeout_seconds":90,"last_status":0,"log":["Listening on 127.0.0.1:3000"],"fault":"app"}}}
```


## HOSTING_INCLUDED

Status: 409 · Surface: api

When: Boost or Promoted was asked for on a copy of one of Whisk's apps whose price includes its
hosting. It is already hosted as a Promoted app is, but for its own sign-in.

Fix: Nothing to buy. Leave the app as it is.

```json
{"error":{"code":"HOSTING_INCLUDED","message":"crm's hosting comes with its price, so it is not sold Boost.","fix":"Nothing to buy: it is already always on, may use up to 4 GB of memory when it needs it, is served through the CDN and has hourly backups.","docs":"https://skill.whisk.run/errors/HOSTING_INCLUDED","details":{"app":"crm","product":"crm"}}}
```

## CONTAINER_CRASHED

Status: - · Surface: deploy, cli

When: the new container exited during start, before it answered its health check (a deploy
fails; `details.log` has its last lines and `details.path` the health path), or a live app's
container exited and its three restarts did too (the app stops; `whisk status` and the app's
`problem` carry the exit code and last lines). The exit code is known only for the second.

Fix: Read the log lines. A crash at start is usually a missing environment variable or secret,
a missing file or a syntax error; run the app with `whisk dev` to see it. Exit code 137 is the
memory limit; reduce memory use or ask for a larger plan. Other codes are the app's own exit.

```json
{"error":{"code":"CONTAINER_CRASHED","message":"The app exited during start, before GET /health answered.","fix":"Read the log lines and fix the cause; run it with whisk dev to see it start. Exit code 137 would mean the memory limit was hit.","docs":"https://skill.whisk.run/errors/CONTAINER_CRASHED","details":{"path":"/health","log":["Error: DATABASE_URL is not set"],"fault":"app"}}}
```

## MIGRATE_FAILED

Status: - · Surface: deploy, cli

When: the `migrate` command exited non-zero, or ran longer than 600 seconds and was stopped
(`details.timed_out`, `details.timeout_seconds`); the previous deploy is still live.
The live app keeps writing while a migration runs, so the database is rolled back only when the
migration removed or changed a definition (a table's columns, constraints, triggers or policies,
an index, a view, a function, a type) or added a unique index: it is then restored to the restore point taken before the migration, the message names
the window whose writes are not in the live database, `details.kept_copy` names the replaced
database (kept for 7 days and readable with `whisk db query --database <kept_copy>`), and
`details.writes_not_kept` holds the window. Where the app's server kept a copy of the database
taken with the restore point, that copy is put back in a moment, `details.from_instant_copy` is
`true` and the window starts when the copy was taken. A migration that changed no definitions
(one in a transaction undoes itself), or only added tables, indexes, views or functions before it
stopped, leaves the database as it is, with `details.restored` `left as it was` and what it added
in `details.added`; data it changed outside a transaction stays changed. A restore point that did not reach
the backup archive fails the deploy before the migration runs, with `details.step` `snapshot`.

Fix: Read the output in `details.log`. Fix the migration and redeploy. Write migrations to run
in one transaction, so a failure leaves nothing to roll back. When `details.added` is set, make
the migration safe to run again (`CREATE ... IF NOT EXISTS`) before redeploying. A migration that needs longer than
600 seconds is split into smaller ones, or its long backfill moves to a function. Exit 126 with
"Operation not permitted" is a program carrying a file capability, which Linux will not start in
Whisk's containers: `fix` says so, and removing the Dockerfile's `setcap` step fixes it. If
`details.kept_copy` is set and users wrote during the window, read their rows from the kept copy
with `whisk db query --database` and write them back.

```json
{"error":{"code":"MIGRATE_FAILED","message":"The migrate command failed (exit 1); the migration changed none of the database's tables, columns, indexes or functions, so the database was left as it was and nothing the app's users wrote was undone.","fix":"Fix the migration using the output below and redeploy. The previous deploy is still live.","docs":"https://skill.whisk.run/errors/MIGRATE_FAILED","details":{"command":"node dist/migrate.js","exit_code":1,"restored":"left as it was","snapshot":"deploy_01J9","log":["error: relation \"notes\" already exists"]}}}
```

## REHEARSAL_FAILED

Status: - · Surface: deploy, cli

When: in an app that follows one of Whisk's products as the business's own code, an update to a
later release ran its migration first on a private copy of the live data, and the migration
exited non-zero or ran longer than 600 seconds and was stopped (`details.timed_out`,
`details.timeout_seconds`). It never ran on the live data, which is unchanged, and the previous
deploy is still live. `details.release` is the release the update brings, `details.from_release`
the one live, `details.command` the migration and `details.log` its last lines. The migration
runs there with `DATABASE_URL` set to the copy and none of the app's secrets. As the
`details.cause_code` of a `PLATFORM_DEPLOY_FAILED` it is instead a rehearsal Whisk could not
carry out, with nothing about the migration.

Fix: Read `details.log`. If `whisk apps info` says the code is a release as Whisk made it, do not
change the code: report it with `whisk feedback --kind bug --code REHEARSAL_FAILED`, naming the
deploy id, and take the release that fixes it once it arrives. If the business changed the code,
find what of its changes the migration meets on this data (a table, column or constraint of its
own, a migration that reads a secret), fix that, and deploy again.

```json
{"error":{"code":"REHEARSAL_FAILED","message":"The migration of release 4 failed on a private copy of the app's data (exit 1), so it never ran on the live data, which is unchanged. The previous deploy is still live.","fix":"Read the log. If the code is a release as Whisk made it, report it with whisk feedback --kind bug --code REHEARSAL_FAILED and the deploy id; otherwise fix what of the business's changes the migration meets on this data and deploy again.","docs":"https://skill.whisk.run/errors/REHEARSAL_FAILED","details":{"command":"npm run migrate","exit_code":1,"log":["ERROR: check constraint \"notes_short\" of relation \"notes\" is violated by some row"],"step":"rehearse","release":4,"from_release":3,"fault":"app"}}}
```

## CUSTOM_SQL_FAILED

Status: - · Surface: deploy, cli

When: in an app that follows one of Whisk's products as the business's own code, the business's own
SQL in `custom/` failed as the database ran it: a syntax error, a table or column that is not there
(often a view in `custom/views` reading a column of Whisk's that the update removed or renamed), or
a lock another session held for more than 10 seconds (`details.sqlstate` `55P03`). All of the
business's SQL runs in one transaction, so none of it was applied. The message names the file and
line; `details.file`, `details.line`, `details.sqlstate` and `details.detail` carry what the
database said, and its hint, when it gave one, is the fix. `details.own_step` is `clear` when the
business's views, functions and triggers could not be taken away before the migration step, of
which nothing then ran, and `apply` when the business's SQL failed after Whisk's migration. After
`apply` the database is put back to the restore point taken before the migration when its
definitions changed, as with `MIGRATE_FAILED` (`details.restored`, `details.kept_copy`,
`details.writes_not_kept`), and left as it was otherwise. With `details.step` `rehearse` it failed
on a private copy of the live data (`details.release`, `details.from_release`) and never ran on the
live data. The previous deploy is still live.

Fix: Fix the file and line the message names and deploy again. A view, function or trigger in
`custom/views` that uses something of Whisk's the update changed is changed to fit Whisk's tables
as the update leaves them. A lock timeout needs no change: deploy again. If `details.kept_copy` is
set and users wrote during the window, read their rows from the kept copy with
`whisk db query --database` and write them back.

```json
{"error":{"code":"CUSTOM_SQL_FAILED","message":"The business's own SQL failed (custom/views/deal_summary.sql, line 3: column d.amount does not exist), so none of it was applied. The migration had changed the database, so the copy of it taken just before the migration started was put back, in 2 seconds. Anything the app's users wrote in the 41 seconds from then until it was put back is not in the live database: Whisk keeps the replaced database as app_crm_pre_1 for 7 days, and whisk db query --database app_crm_pre_1 reads it.","fix":"Fix the file and line the message names and deploy again. A view, function or trigger in custom/views that uses something of Whisk's the update changed is changed to fit Whisk's tables as the update leaves them.","docs":"https://skill.whisk.run/errors/CUSTOM_SQL_FAILED","details":{"step":"own-sql","own_step":"apply","file":"custom/views/deal_summary.sql","line":3,"sqlstate":"42703","restored":"restored","from_instant_copy":true,"kept_copy":"app_crm_pre_1","writes_not_kept":{"from":"2026-11-11T09:00:00Z","until":"2026-11-11T09:00:41Z"},"fault":"app"}}}
```

## CUSTOM_SQL_REFUSED

Status: - · Surface: deploy, cli

When: in an app that follows one of Whisk's products as the business's own code, the business's own
SQL in `custom/` would break the wall that keeps it from Whisk's tables, so Whisk ran none of it.
The wall refuses a command other than those that make, change and drop tables, indexes, sequences,
views, functions, types, triggers, policies and statistics or comment on them; in
`custom/migrations`, anything made or changed outside schema `custom`, and a table of the
business's that uses one of Whisk's (a foreign key to it, or a type or function of Whisk's); in
`custom/views`, anything made or changed outside schema `custom_views` other than a trigger whose
function is there, and a table, whose rows would go on every update; anything outside
`custom_views` that uses what `custom/views` makes; a change to `custom.whisk_migrations`, where
Whisk keeps the migrations that ran; and a file that commits, rolls back or starts a transaction.
`details.file` names the file or folder, `details.detail` lists more of what was found and the fix
says what to do instead; what happened to the database reads as for `CUSTOM_SQL_FAILED`. A deploy
whose code holds `custom/` files Whisk cannot run at all (a name that is not letters, digits, `_`,
`-` and `.` ending `.sql`, a link, a file over 256 KiB or not UTF-8 text, the two folders over 2
MiB together), or an app without a database of its own, fails with this code before anything runs.
The previous deploy is still live.

Fix: Change what the message names and deploy again. The business's tables go in
`custom/migrations`, in schema `custom`, and link to Whisk's records by their id alone, without a
foreign key. Views, functions and triggers that read or act on Whisk's tables go in `custom/views`,
in schema `custom_views`, which Whisk makes again on every update. Take COMMIT, ROLLBACK, BEGIN and
SAVEPOINT out of the files. A file Whisk cannot run is renamed, made a plain file or split.

```json
{"error":{"code":"CUSTOM_SQL_REFUSED","message":"The business's own SQL failed (custom/migrations: table custom.deal_notes uses table public.deals, which is Whisk's, so an update of Whisk's could not change it), so none of it was applied. The database's tables, columns, indexes and functions had not changed, so it was left as it was and nothing the app's users wrote was undone.","fix":"Link your tables to Whisk's records by their id alone, without a foreign key, or Whisk's types and functions. A view, function or trigger that reads or acts on Whisk's tables goes in custom/views.","docs":"https://skill.whisk.run/errors/CUSTOM_SQL_REFUSED","details":{"step":"own-sql","own_step":"apply","file":"custom/migrations","restored":"left as it was","fault":"app"}}}
```

## CUSTOM_MIGRATION_CHANGED

Status: - · Surface: deploy, cli

When: in an app that follows one of Whisk's products as the business's own code, a file in
`custom/migrations` that already ran on this database has changed since. Whisk runs each of these
files once and keeps its SHA-256, so it ran none of the business's SQL. `details.file` names the
file and the fix says what to do; what happened to the database reads as for `CUSTOM_SQL_FAILED`.
The previous deploy is still live.

Fix: Put the file back as it was when it ran (`git log -p -- <file>` shows it) and make the change
in a new file in `custom/migrations`, named to sort after it, then deploy again.

```json
{"error":{"code":"CUSTOM_MIGRATION_CHANGED","message":"The business's own SQL failed (custom/migrations/001_deal_notes.sql has changed since it ran on this database), so none of it was applied. The database's tables, columns, indexes and functions had not changed, so it was left as it was and nothing the app's users wrote was undone.","fix":"A migration runs once, so put back the file as it was when it ran and make the change in a new file in custom/migrations.","docs":"https://skill.whisk.run/errors/CUSTOM_MIGRATION_CHANGED","details":{"step":"own-sql","own_step":"apply","file":"custom/migrations/001_deal_notes.sql","restored":"left as it was","fault":"app"}}}
```

## DATA_ROLLBACK_FAILED

Status: - · Surface: deploy, cli

When: `whisk rollback --data` could not finish on Whisk's side. The deploy fails as
`PLATFORM_DEPLOY_FAILED` with this code as `details.cause_code` and `details.step` `restore`.
Whatever it changed is put back first: the database it set aside takes the live one's place again
and the version that was live runs on it, so the app is as it was before the rollback. The
deploy's `data.state` says which: `unchanged` when it ended before it changed the data,
`given_back` when it put the data back and then gave it back.

Fix: Do not change the code. Run `whisk rollback --data` again; if it stops the same way, wait a
few minutes and run it again.

```json
{"error":{"code":"DATA_ROLLBACK_FAILED","message":"The rollback with its data could not finish, so what it changed was put back and the version that was live runs on its data again.","fix":"Run whisk rollback --data again; if it stops the same way, wait a few minutes and run it again.","docs":"https://skill.whisk.run/errors/DATA_ROLLBACK_FAILED","details":{"step":"restore","fault":"platform"}}}
```

## PLATFORM_DEPLOY_FAILED

Status: - · Surface: deploy, cli

When: a deploy could not finish for a reason outside the app's code. `details.fault` is
`platform`, `details.cause_code` names the part that failed (`NODE_DOWN`, `IMAGE_PULL_FAILED`,
`POLICY_APPLY_FAILED`, `DATABASE_FAILED`, `BUILD_FAILED` for the builder, `PACKAGE_CHECK_FAILED`
for the check before the build, `MIGRATE_FAILED`, and so on), `details.step_code` the deploy step
when that differs, and `details.step` the step. Whatever was live before the deploy stays live.
The CLI exits 5, not 6.

The message says the deploy could not finish, not whose fault it was; `details.fault` is how an
agent tells.

Fix: Do not change the code. Run `whisk deploy` again; if it stops the same way, wait a few
minutes and run it again.

```json
{"error":{"code":"PLATFORM_DEPLOY_FAILED","message":"This deploy could not finish. Whatever was live before it is still live.","fix":"Run whisk deploy again; if it stops the same way, wait a few minutes and run it again.","docs":"https://skill.whisk.run/errors/PLATFORM_DEPLOY_FAILED","details":{"step":"migrate","cause_code":"POLICY_APPLY_FAILED","fault":"platform"}}}
```

## DEPLOY_FAILED

Status: - · Surface: cli

When: a deploy `whisk deploy` was following ended `failed` and the platform recorded no error
code for it, so the CLI cannot name a more specific one. `details` names `deploy_id` and
`status`, and `details.log` holds the last lines of the build or app log when there are any.
The CLI exits 6.

Fix: Run `whisk deploys info <id>` for the phases and `whisk logs` for the app's output, fix
the cause, and run `whisk deploy` again. If nothing in either points at the app, report it with
`whisk feedback --kind bug --code DEPLOY_FAILED`.

```json
{"error":{"code":"DEPLOY_FAILED","message":"Deploy 01J9 ended with status failed and no error was recorded.","fix":"Run whisk deploys info 01J9 for the phases, fix the cause, and run whisk deploy again.","docs":"https://skill.whisk.run/errors/DEPLOY_FAILED","details":{"deploy_id":"01J9","status":"failed"}}}
```

## DEPLOY_CANCELLED

Status: - · Surface: deploy, cli

When: someone cancelled the deploy, or a newer push superseded it.

Fix: Nothing, if a newer deploy replaced it. Otherwise run `whisk deploy` again.

```json
{"error":{"code":"DEPLOY_CANCELLED","message":"Deploy 01J9 was cancelled by ana@acme.example.","fix":"Run whisk deploy again if the cancellation was not intended.","docs":"https://skill.whisk.run/errors/DEPLOY_CANCELLED","details":{"deploy_id":"01J9","cancelled_by":"ana@acme.example"}}}
```

## DEPLOY_IN_PROGRESS

Status: - · Surface: cli

When: `whisk deploy` would wait on a deploy in the same environment that has sat `queued` or
`building` for 25 minutes or more, longer than any build may run (`BUILD_TIMEOUT`): the remote
already had the commit and that commit's deploy is the one stuck, or `git push` lost its
connection to the platform while such a deploy was there. `details` names `deploy_id`,
`status`, `environment`, `since` (when it entered that status), `waited_seconds`, and
`commit_sha`; after a push, git's last lines in `details.git`. The platform itself ends a
deploy nothing is working on within a few minutes, so this is rare. The CLI exits 1.

Fix: Wait for it (`whisk deploys info <id>`), or cancel it with `whisk deploys cancel <id>` and
run `whisk deploy` again, which builds the commit again when its build never finished.

```json
{"error":{"code":"DEPLOY_IN_PROGRESS","message":"Deploy 01J9 has been building for 47 minutes without finishing.","fix":"Wait for it with whisk deploys info 01J9, or cancel it with whisk deploys cancel 01J9 and run whisk deploy again.","docs":"https://skill.whisk.run/errors/DEPLOY_IN_PROGRESS","details":{"deploy_id":"01J9","status":"building","environment":"production","since":"2026-10-06T09:13:00Z","waited_seconds":2820,"commit_sha":"3f9c2a1b7d0e4c55a1b2c3d4e5f60718293a4b5c"}}}
```

## NEEDS_DEPLOY

Status: 503 · Surface: edge

When: a sleeping app was asked to wake but its container no longer exists on the node, for
example after a node rebuild. The platform redeploys the last live build automatically.

Fix: Wait a minute and retry. If it persists, run `whisk deploy`.

```json
{"error":{"code":"NEEDS_DEPLOY","message":"job-tracker is being redeployed and will answer shortly.","fix":"Retry in a minute. If the app still does not answer, run whisk deploy.","docs":"https://skill.whisk.run/errors/NEEDS_DEPLOY","details":{"app":"job-tracker"}}}
```

## POLICY_APPLY_FAILED

Status: - · Surface: deploy

When: the container or the migration could not be given its network rules, so it was not
started. A platform fault; the database is untouched and the previous deploy stays live. A
deploy that meets it fails as `PLATFORM_DEPLOY_FAILED` with this code as `details.cause_code`.

Fix: Retry `whisk deploy`. If it keeps failing, check `https://whisk.run/status`.

```json
{"error":{"code":"POLICY_APPLY_FAILED","message":"The container could not be given its network rules, so it was not started.","fix":"Run whisk deploy again. If it keeps failing, see https://whisk.run/status.","docs":"https://skill.whisk.run/errors/POLICY_APPLY_FAILED","details":{}}}
```

## CSRF_REJECTED

Status: 403 · Surface: edge, auth, api

When: a non-GET request with cookies (the platform session or the app's own) came from anywhere
but the app's own pages: `Sec-Fetch-Site` was `cross-site` or `same-site` (another app on the apps
domain), or the `Origin` host differed from the request host. On the sign-in host, any POST whose
`Origin` is not that host. On the API, a request that changes state with the Whisk session cookie
whose `Origin` is not the dashboard, or, with no `Origin`, whose `Sec-Fetch-Site` is `cross-site`
or `same-site`.

Fix: Make the request from the app's own pages (on the API, from the dashboard). For a deliberate
cross-site embed, list the route under `routes.csrf_off`. API clients should send a bearer token
instead of a cookie.

```json
{"error":{"code":"CSRF_REJECTED","message":"A POST to /notes with cookies came from another site or another app.","fix":"Send the request from the app's own pages, or list /notes under routes.csrf_off in whisk.yaml if a cross-site POST is intended.","docs":"https://skill.whisk.run/errors/CSRF_REJECTED","details":{"route":"/notes","sec_fetch_site":"cross-site"}}}
```

## REAUTH_REQUIRED

Status: 403 · Surface: auth

When: on the sign-in host, a signed-in person asked to add or remove a passkey, or to set, change
or remove their password, more than ten minutes after they last proved who they are: the sign-in
that made their session, or a confirmation since. Nothing was changed. The pages show the confirm
page instead; the passkey ceremony's script gets this answer.

Fix: Open `/passkeys/confirm` on the sign-in host and confirm it's you with a passkey, your
password or an emailed code (or your company's sign-in, when your company signs you in), then
make the change within ten minutes.

```json
{"error":{"code":"REAUTH_REQUIRED","message":"Confirm it's you before you add a passkey.","fix":"Open https://auth.whisk.run/passkeys/confirm, confirm with a passkey, your password or an emailed code, then try again within ten minutes.","docs":"https://skill.whisk.run/errors/REAUTH_REQUIRED"}}
```

## PASSKEY_REQUIRED

Status: 403 · Surface: api, dashboard, edge

When: a member of a business acted in it through a session that began with an emailed code or a
password, and an owner of the business turned on "Everyone signs in with a passkey or company
sign-in". Only that business refuses the session: the person stays signed in and acts in their
other businesses as before. An app of the business answers its private routes with this too, and
serves its public routes as to anyone. An owner turning the setting on from such a session gets
it as well, so nobody shuts themselves out.

Fix: Sign out, then sign in on the sign-in host with your passkey (or your company's sign-in). If
you have no passkey yet, add one at `/passkeys` on the sign-in host first, then sign in with it.

```json
{"error":{"code":"PASSKEY_REQUIRED","message":"Acme asks everyone to sign in with a passkey or company sign-in, and this session began with an emailed code or a password.","fix":"Sign out, then sign in at https://auth.whisk.run/session/login with your passkey. No passkey yet? Add one at https://auth.whisk.run/passkeys first, then sign in with it.","docs":"https://skill.whisk.run/errors/PASSKEY_REQUIRED","details":{"method":"code","org":"acme"}}}
```

## SSO_REQUIRED

Status: 403 · Surface: api, dashboard, edge

When: a member of a business that requires company sign-in (single sign-on enabled and its
domain verified) acted in it through a session its own identity provider did not make: an
emailed code, a password, a passkey, or another business's provider. It applies to every member,
whatever the domain of their email. Only that business refuses the session; an app of the
business answers its private routes with this too.

Fix: Sign out, then sign in on the sign-in host with your email at the business's domain, which
sends you to its provider. If you are in the business under another email, ask an owner to
invite your address at the business's domain.

```json
{"error":{"code":"SSO_REQUIRED","message":"Acme signs its people in through its own provider, and this session did not come from it.","fix":"Sign out, then sign in at https://auth.whisk.run/session/login with your @acme.com email. If you are in Acme under another email, ask an owner to invite your @acme.com address.","docs":"https://skill.whisk.run/errors/SSO_REQUIRED","details":{"domain":"acme.com","method":"code","org":"acme"}}}
```

## PATH_AMBIGUOUS

Status: 400 · Surface: edge, auth

When: the request path has a `.` or `..` segment, counted after percent-decoding and splitting
on `/` and `\` (so `%2e%2e`, `..%2f` and `..\` count), or does not percent-decode. The edge
classifies routes on the path as sent, and an app that resolves dot segments could serve a
different route than the one the edge classified, so it refuses the path instead of guessing. Browsers resolve dot segments before sending, so pages never see this.

Fix: Send the path already resolved, as a browser does: `/a/b/../c` is `/a/c`.

```json
{"error":{"code":"PATH_AMBIGUOUS","message":"The request path has a . or .. segment, so the app could serve a different route than the one it names.","fix":"Send the path already resolved, as a browser does: /a/b/../c is /a/c.","docs":"https://skill.whisk.run/errors/PATH_AMBIGUOUS","details":{}}}
```

## CDN_ORIGIN_REQUIRED

Status: 403 · Surface: edge

When: a request for a hostname that a CDN fronts reached Whisk without coming through the CDN.

Fix: Send the request to the hostname's public address.

```json
{"error":{"code":"CDN_ORIGIN_REQUIRED","message":"This hostname accepts requests only through its CDN.","fix":"Send the request to the hostname's public address.","docs":"https://skill.whisk.run/errors/CDN_ORIGIN_REQUIRED","details":{"hostname":"app.acme.com"}}}
```

## CHALLENGE_REQUIRED

Status: 403 · Surface: edge

When: a POST to a route in `routes.challenge` carried no solved Altcha payload, or an invalid
one. The body contains a fresh challenge.

Fix: Solve `details.challenge` with the Altcha widget or library and resend with the solution in
the `altcha` form field or the `X-Altcha` header.

```json
{"error":{"code":"CHALLENGE_REQUIRED","message":"POST /contact needs a solved challenge.","fix":"Solve the challenge in details with the Altcha widget and resend with the payload in the altcha form field or the X-Altcha header.","docs":"https://skill.whisk.run/errors/CHALLENGE_REQUIRED","details":{"route":"/contact","challenge":{"algorithm":"SHA-256","challenge":"…","salt":"…","signature":"…","maxnumber":100000}}}}
```

## API_BUSY

Status: 503 · Surface: api

When: the control plane is already working on as many API requests as it takes at once, so it
answered this one straight away instead of making it wait behind the others. Nothing was changed.
`Retry-After` is 1.

Fix: Retry after a second. A client that sends many requests at once should send fewer.

```json
{"error":{"code":"API_BUSY","message":"Whisk is working on as many API requests as it takes at once.","fix":"Retry after a second. Nothing was changed.","docs":"https://skill.whisk.run/errors/API_BUSY","details":{"limit":256,"retry_after":1}}}
```

## RATE_LIMITED

Status: 429 · Surface: edge, api, auth

When: a client exceeded a rate limit: per IP for a visitor who is not signed in, per user for
one who is, per app, or per token or agent on the API (`details.scope` is `api`, 600 calls a minute); or sent more feedback in an hour than `POST /v1/feedback` takes
(`details.scope` is `feedback`); or an app's own service token added or removed more than 30
custom domains, or asked to verify more than 120, in an hour (`details.scope` is
`app_domains`); or sent more than ten browser error reports in a minute from
one network address to `POST /v1/client-errors` (`details.scope` is `client_errors`); or started
more than ten device logins (`POST /v1/device/code`)
or polled more than sixty times (`POST /v1/device/token`) in a minute from one network address;
or an app registered more than twenty sending domains of its own in an hour (`details.scope` is
`email_domains`).
On the sign-in host, more than five emailed codes for one address
or thirty from one network address in an hour (codes the dashboard asks for to confirm a session
count too, `details.scope` `confirm_codes`), or ten wrong passwords for one address or fifty
from one network address. `Retry-After` says when to try again.

At an app's edge, `details.scope` says which of the app's limits it was, with its `limit` and
`window_seconds`: `visitor` (requests from one address not signed in), `visitor_posts` (POSTs
from one address not signed in, counted on top of `visitor`), `person` (a signed-in person),
`app` (the whole app) or `page_files` (a page's own files from one address). When the app names
its installs' header (`routes.device_header`), a request not signed in that carries it is counted
by install instead of address: `device` (requests from one install), `device_posts` (its POSTs,
on top of `device`) and `devices` (every install at one address together, ten times `device`).
The business's plan sets each.

Fix: Wait `Retry-After` seconds. If a legitimate client hits the limit, the message names it;
someone signed in is counted on their own rather than by the address an office shares, an app's
own desktop or phone clients can be counted per install with `routes.device_header`, and an
owner can move to a larger plan.

```json
{"error":{"code":"RATE_LIMITED","message":"More than 120 POSTs a minute from this address to this app.","fix":"Wait the number of seconds in Retry-After and retry. Someone not signed in is counted by their network address, which an office shares, or by their install when the app names its install header (routes.device_header); a signed-in person is counted on their own. The business's plan sets the limits.","docs":"https://skill.whisk.run/errors/RATE_LIMITED","details":{"scope":"visitor_posts","limit":120,"window_seconds":60,"retry_after":23}}}
```

## BODY_TOO_LARGE

Status: 413 · Surface: edge, api, hooks

When: a request body exceeded the limit: 8 MB on app routes (32 MB on Business), 5 MB on the
webhook ingress, 1 MB on the API. On a call to a connection: 1 MiB where the recipe signs the
body or fills values into it, 32 MiB where it only matches operations on it (a model call with a
picture or a document inside), and no limit where it does not read the body.

Fix: For file uploads, request a signed upload URL and send the file directly to storage. For
anything else, send less.

```json
{"error":{"code":"BODY_TOO_LARGE","message":"The request body is 12.4 MB; the limit on this route is 8 MB.","fix":"For files, POST /v1/orgs/acme/apps/job-tracker/uploads to get a signed URL and upload directly to storage.","docs":"https://skill.whisk.run/errors/BODY_TOO_LARGE","details":{"limit_bytes":8388608,"received_bytes":13002342}}}
```

## WEBHOOK_UNVERIFIED

Status: 401 · Surface: hooks

When: a delivery to `hooks.whisk.run` failed signature verification, or its timestamp was
outside the preset's tolerance. The event is stored with `verified: false`, visible in the
dashboard, and never delivered to the app.

Fix: Check that the secret set for the source matches the provider's signing secret, and that
the preset matches the provider. Replay from the dashboard is not possible for unverified events;
ask the provider to resend after fixing the secret.

```json
{"error":{"code":"WEBHOOK_UNVERIFIED","message":"The signature on this delivery to source stripe did not verify.","fix":"Confirm STRIPE_WEBHOOK_SECRET matches the signing secret shown in the Stripe dashboard for this endpoint and that the source uses the stripe preset. Then resend the event from Stripe.","docs":"https://skill.whisk.run/errors/WEBHOOK_UNVERIFIED","details":{"source":"stripe","reason":"signature_mismatch","event_id":"01J9"}}}
```

## WEBHOOK_SOURCE_UNKNOWN

Status: 404 · Surface: hooks

When: the URL names an org, app or source that does not exist, or a `token` preset URL is
missing its token.

Fix: Copy the URL printed by `whisk webhooks add` or shown in the dashboard exactly.

```json
{"error":{"code":"WEBHOOK_SOURCE_UNKNOWN","message":"No webhook source named stripe-live exists on app job-tracker.","fix":"Use the exact URL from whisk webhooks list, or declare the source under webhooks in whisk.yaml and deploy.","docs":"https://skill.whisk.run/errors/WEBHOOK_SOURCE_UNKNOWN","details":{"org":"acme","app":"job-tracker","source":"stripe-live"}}}
```

## WEBHOOK_DEAD

Status: - · Surface: run, cli

When: a verified event could not be delivered to the handler after every retry (1m, 5m, 30m,
2h, 12h). It is dead-lettered and can be replayed.

Fix: Fix the handler so it answers 2xx within 30 seconds, deploy, then replay with
`whisk webhooks replay <source> <event-id>`.

```json
{"error":{"code":"WEBHOOK_DEAD","message":"Event 01J9 from source stripe was not delivered after 5 attempts; the last response was 500.","fix":"Fix the handler at /hooks/stripe so it answers 2xx within 30 seconds, deploy, then run whisk webhooks replay stripe 01J9.","docs":"https://skill.whisk.run/errors/WEBHOOK_DEAD","details":{"source":"stripe","event_id":"01J9","attempts":5,"last_status":500}}}
```

## INBOX_NOT_DECLARED

Status: 404 · Surface: api, cli, stub

When: a request needs the app's inbox (`GET`'s domains, `POST .../inbox/domains`, `whisk inbox
send`, the stub's `POST /v1/stub/inbox`) and `whisk.yaml` declares no `inbox`. `GET .../inbox`
itself answers `declared: false` instead.

Fix: Add `inbox:` with `handler:` naming the route that receives each message to `whisk.yaml`,
write that route, and push (or restart `whisk dev`).

```json
{"error":{"code":"INBOX_NOT_DECLARED","message":"lab-results declares no inbox, so it receives no email.","fix":"Add inbox: with handler: /inbound/email (the route that receives each message) to whisk.yaml and push.","docs":"https://skill.whisk.run/errors/INBOX_NOT_DECLARED","details":{"app":"lab-results"}}}
```

## INBOX_DOMAIN_TAKEN

Status: 409 · Surface: api, cli

When: a receiving domain cannot be added to this app: another app already receives at it, the
business sends from it (a sending domain cannot also be a receiving one), another business holds
it at the provider, or it is one of Whisk's own domains. `details.reason` says which.

Fix: Use a subdomain only this app receives at, such as `results.yourbusiness.com`. If another app
of the business has it, remove it there first (`whisk inbox domains remove <id>`).

```json
{"error":{"code":"INBOX_DOMAIN_TAKEN","message":"results.acme.example cannot receive mail for this app: another app receives mail at it.","fix":"Use a subdomain only this app receives at, such as results.yourbusiness.com. If another app of yours has it, remove it there first.","docs":"https://skill.whisk.run/errors/INBOX_DOMAIN_TAKEN","details":{"domain":"results.acme.example","reason":"another app receives mail at it"}}}
```

## INBOX_ADDRESS_INVALID

Status: 400 · Surface: api, cli, stub

When: an address was created for an app's inbox with a name that is not lower-case letters, digits
and hyphens of up to 40 characters, or a label longer than 100 characters or over more than one
line.

Fix: Send a name like `northside` or `lab-2`, with no dots, spaces or `@`, and a short label on one
line.

```json
{"error":{"code":"INBOX_ADDRESS_INVALID","message":"An address name is lower-case letters, digits and hyphens, up to 40 characters.","fix":"Send a name like northside or lab-2, with no dots, spaces or @.","docs":"https://skill.whisk.run/errors/INBOX_ADDRESS_INVALID","details":{"name":"North Side"}}}
```

## INBOX_ADDRESS_TAKEN

Status: 409 · Surface: api, cli, stub

When: an address was created with a name the app's inbox already has.

Fix: List the app's addresses and use the one it has, or pick another name.

```json
{"error":{"code":"INBOX_ADDRESS_TAKEN","message":"This app already has an address named northside.","fix":"List the app's addresses and use the one it has, or pick another name.","docs":"https://skill.whisk.run/errors/INBOX_ADDRESS_TAKEN","details":{"name":"northside"}}}
```

## INBOX_ADDRESS_LIMIT

Status: 409 · Surface: api, cli, stub

When: an address was created for an app that already has 100000.

Fix: Remove addresses the app no longer uses, or tell one address's mail apart by its tag
(`name+tag@…`).

```json
{"error":{"code":"INBOX_ADDRESS_LIMIT","message":"An app has at most 100000 addresses.","fix":"Remove addresses the app no longer uses, or tell one address's mail apart by its tag (name+tag@…).","docs":"https://skill.whisk.run/errors/INBOX_ADDRESS_LIMIT","details":{"limit":100000}}}
```

## INBOX_UNAVAILABLE

Status: 503 · Surface: api, cli

When: a receiving domain was added or verified while the platform has no receiving provider set
up (nobody has connected Resend yet). Mail sent to the app's address in the meantime is not
kept.

Fix: Try again later, once the platform's team has connected receiving.

```json
{"error":{"code":"INBOX_UNAVAILABLE","message":"Whisk is not set up to receive email yet.","fix":"Try again later, once receiving is set up. Messages sent before then are not kept.","docs":"https://skill.whisk.run/errors/INBOX_UNAVAILABLE","details":{}}}
```

## INBOX_MESSAGE_DROPPED

Status: 409 · Surface: api, cli, stub

When: a replay named an inbox message that was dropped rather than delivered: it was too large,
over the inbox's rate or daily limits, from a sender `allow_from` does not accept, unreadable, or
it arrived while the business was paused. Its `reason` says which. Nothing of it was stored but
the record, so there is nothing to send.

Fix: Nothing to replay. Ask the sender to send it again once the cause is fixed: add them to
`inbox.allow_from` and push, wait for the limit to reset, or ask for a smaller message.

```json
{"error":{"code":"INBOX_MESSAGE_DROPPED","message":"Message 01J9 was dropped (sender_not_allowed), so there is nothing to replay.","fix":"Ask the sender to send it again once the cause is fixed; for sender_not_allowed, add them to inbox.allow_from in whisk.yaml and push first.","docs":"https://skill.whisk.run/errors/INBOX_MESSAGE_DROPPED","details":{"event_id":"01J9","reason":"sender_not_allowed"}}}
```

## DELIVERY_UNVERIFIED

Status: 401 · Surface: container

When: a request to a webhook handler did not carry a valid `X-Whisk-Delivery-Signature`
under the app's `WHISK_DELIVERY_KEY`, or carried `X-Whisk-Service-App`, so it is not a
delivery from the platform. The app's own handler answers this, through the templates'
delivery helper; the platform never sends an unsigned delivery.

Fix: If a genuine delivery is refused, the handler is checking the wrong bytes: verify
`v1=hex(HMAC-SHA256(key, id + "\n" + received_at + "\n" + raw_body))` against
`fixtures/deliveries/`. Anything else is another caller reaching the handler and the refusal
is correct.

```json
{"error":{"code":"DELIVERY_UNVERIFIED","message":"This request is not a delivery from the platform.","fix":"Webhook handlers accept only signed platform deliveries; call the app through its public routes instead.","docs":"https://skill.whisk.run/errors/DELIVERY_UNVERIFIED","details":{"handler":"/hooks/stripe"}}}
```

## INVOKE_FOREIGN

Status: 403 · Surface: run

When: a function called `step.invoke` on a function of another app. One workflow engine serves
every app, so the edge refuses the engine's call into the invoked app unless the invocation came
from that same app. The invoking step fails with this error and the invoked function never runs.

Fix: Invoke only your own app's functions. To use another app, call its service route with
`WHISK_SERVICE_TOKEN` (app-to-app calls).

```json
{"error":{"code":"INVOKE_FOREIGN","message":"Another app's function tried to invoke a function of this app.","fix":"A function can invoke only functions of its own app. To use another app, call its service route with your service token.","docs":"https://skill.whisk.run/errors/INVOKE_FOREIGN"}}
```

## RUN_PARKED

Status: 409 · Surface: api, run, cli

When: a function run failed after its retries, or a run guard stopped it (`RUN_STEP_LIMIT`,
`RUN_CONCURRENCY_LIMIT`). The run is parked with its error and the owner is notified;
`details.step` names the step that failed. A function a guard parked refuses the events that
would start it with this code, from the API and from the SDK's own event calls alike, until
the next deploy to go live declares it again.

Fix: Read the step error with `whisk runs show <id>`, fix the code, deploy, and replay with
`whisk runs replay <id>`. For a parked function, fix it so its runs stay within the limit and
deploy: the deploy lifts the parking when it goes live.

```json
{"error":{"code":"RUN_PARKED","message":"Run 01J9 of nightly-margin failed at step compute-margins after 3 retries.","fix":"Run whisk runs show 01J9 to see the step error, fix it, deploy, then whisk runs replay 01J9.","docs":"https://skill.whisk.run/errors/RUN_PARKED","details":{"run_id":"01J9","function":"nightly-margin","step":"compute-margins","attempts":4,"error":"TypeError: cannot read properties of undefined"}}}
```

## RUN_STEP_LIMIT

Status: - · Surface: run

When: a single run executed more than 1,000 steps, which almost always means a loop with no
exit. The run is parked.

Fix: Bound the loop, or split the work across events so each run stays small.

```json
{"error":{"code":"RUN_STEP_LIMIT","message":"Run 01J9 of sync-contacts executed 1,000 steps and was stopped.","fix":"Bound the loop in sync-contacts or emit one event per page of work so each run stays under 1,000 steps.","docs":"https://skill.whisk.run/errors/RUN_STEP_LIMIT","details":{"run_id":"01J9","function":"sync-contacts","limit":1000}}}
```

## RUN_STEP_FAILED

Status: - · Surface: run

When: a step of a workflow run threw. The run's page carries it on the step, with the step's
input and output beside it; the run's own `error` is its first failed step's.

Fix: Read the step's error and the app's logs, fix the code, push, and replay the run.

```json
{"error":{"code":"RUN_STEP_FAILED","message":"Step charge-card failed: Error: card declined.","fix":"Read the step's error and the app's logs, fix the code, push, and replay the run.","docs":"https://skill.whisk.run/errors/RUN_STEP_FAILED","details":{"step":"charge-card","stack":"Error: card declined\n    at charge (/app/dist/steps.js:12:9)"}}}
```

## RUN_FAILED

Status: - · Surface: run

When: a workflow run failed with an error the app's code threw, in the function body or in a
step, and no step of the run names it (a failed step is `RUN_STEP_FAILED`). The message is the
error's name and message, `details.stack` its stack, and `details.fault` is `app`.

Fix: Read the error and the app's logs, fix the code, push, and replay the run.

```json
{"error":{"code":"RUN_FAILED","message":"The function failed: TypeError: Cannot read properties of undefined (reading 'id').","fix":"Read the error and the app's logs, fix the code, push, and replay the run.","docs":"https://skill.whisk.run/errors/RUN_FAILED","details":{"fault":"app","stack":"TypeError: Cannot read properties of undefined (reading 'id')\n    at sync (/app/dist/sync.js:14:22)"}}}
```

## RUN_APP_UNREACHABLE

Status: - · Surface: run

When: Whisk's edge answered for the app while a run was in progress because the app no longer
did: its process exited or crashed, or a deploy replaced its container mid-run. The engine
records the edge's 502 with no step output. A memory kill is `APP_OUT_OF_MEMORY` instead, and
an edge that could not wake the app is `PLATFORM_RUN_INTERRUPTED`. `details.fault` is `app`.

Fix: Read the app's logs around the run's end for an exit or a crash, fix it, and replay the
run.

```json
{"error":{"code":"RUN_APP_UNREACHABLE","message":"The app stopped answering at 06:33:31 UTC while this run was in progress: its process exited or crashed, or a deploy replaced its container. Your server returned HTTP 502 before the SDK responded.","fix":"Read the app's logs around that time (whisk logs --since) for an exit or a crash, fix it, and replay the run. A memory kill would say APP_OUT_OF_MEMORY instead.","docs":"https://skill.whisk.run/errors/RUN_APP_UNREACHABLE","details":{"fault":"app","engine_error":"Your server returned HTTP 502 before the SDK responded."}}}
```

## PLATFORM_RUN_INTERRUPTED

Status: - · Surface: run

When: Whisk cut a workflow run off: the engine lost its connection to the app, which it reaches
only through Whisk's edge (in practice the edge restarting during a Whisk release), or the edge
could not wake the app (`details.cause_code`, such as `WAKE_TIMEOUT`). Nothing in the app caused
it, and `details.fault` is `platform`. Whisk runs the interrupted run again once, from the same
trigger, within a minute and while the failure is under two hours old; the new run's id is
`details.rerun_run_id` and the run's `rerun_run_id`, and the new run carries `rerun_of`. A run
that is itself a re-run is not run again, and nor is a scheduled run that a later run of its
function has already followed. Only a run that had finished no step is re-run, so nothing that
completed runs twice; a run with a finished step is left to replay. A function with `retries`
has the lost step retried inside the same run by the engine instead.

Fix: Do not change the code. If `details.rerun_run_id` is set, follow that run instead; otherwise
replay the run once its finished steps can safely run again.

```json
{"error":{"code":"PLATFORM_RUN_INTERRUPTED","message":"Whisk lost its connection to the app at 06:33:31 UTC while this run was in progress, most likely because Whisk's edge restarted during a Whisk release. Nothing in your code caused it.","fix":"Do not change your code for this. When no step of the run had finished, Whisk runs it again once by itself and details.rerun_run_id names the new run. Otherwise replay it with whisk runs replay once you know its finished steps can safely run again.","docs":"https://skill.whisk.run/errors/PLATFORM_RUN_INTERRUPTED","details":{"fault":"platform","engine_error":"Unable to reach SDK URL","rerun_run_id":"01M3P163Z5V68KBQ34J4FD51EA"}}}
```

## RUN_CONCURRENCY_LIMIT

Status: - · Surface: run

When: more runs of one function were in flight at once than the plan allows (the plan's
`concurrent_runs`, 20 by default), which almost always means an event sent in a loop. The
function is parked; the runs already started finish.

Fix: Send one event carrying a batch instead of one per item, or let the runs drain and push
again; a push declares the function again and lifts the parking.

```json
{"error":{"code":"RUN_CONCURRENCY_LIMIT","message":"sync-contacts had 41 runs in flight at once, over the limit of 20, and was parked.","fix":"Send one event carrying a batch instead of one per item, then push to lift the parking.","docs":"https://skill.whisk.run/errors/RUN_CONCURRENCY_LIMIT","details":{"function":"sync-contacts","limit":20,"observed":41}}}
```

## RUN_REPLAY_REFUSED

Status: 422 · Surface: api

When: `whisk runs replay` (`POST .../runs/:id/replay`) reached the workflow engine and the
engine refused to start the run again. The refusal is the engine's final answer for that run, so
retrying the replay gets the same one. `details.engine_reason` is the engine's own words.

Fix: Start a new run instead: send the event again with whisk events send, or for a scheduled
function run whisk cron run <function>. Trying the replay again gets the same answer.

```json
{"error":{"code":"RUN_REPLAY_REFUSED","message":"The workflow engine refused to start run 01J9 of sync again: event name is reserved for internal use.","fix":"Start a new run instead: send the event again with whisk events send, or for a scheduled function run whisk cron run sync. Trying the replay again gets the same answer.","docs":"https://skill.whisk.run/errors/RUN_REPLAY_REFUSED","details":{"run_id":"01J9","function":"sync","engine_status":400,"engine_reason":"event name is reserved for internal use"}}}
```

## EVENT_RATE_LIMITED

Status: 429 · Surface: api

When: the org sent more events per minute than the plan allows. The event was not accepted.

Fix: Wait `Retry-After` and resend, or batch: one event carrying a list is one event.

```json
{"error":{"code":"EVENT_RATE_LIMITED","message":"acme sent more than 600 events in a minute.","fix":"Wait 17 seconds and resend, or send one event carrying a batch instead of one per item.","docs":"https://skill.whisk.run/errors/EVENT_RATE_LIMITED","details":{"limit":600,"window_seconds":60,"retry_after":17}}}
```

## GRAPH_DRIFT

Status: - · Surface: run, cli

When: observed runs of a function executed a step that is not in its declared graph, or a
declared step has never run. Reported by `whisk functions graph` and the dashboard; runs are not
affected.

Fix: Update the graph file to match the code, or the code to match the graph. `whisk doctor`
flags step names that appear in one but not the other before you deploy.

```json
{"error":{"code":"GRAPH_DRIFT","message":"po-approval ran step notify-buyer, which is not in workflows/po-approval.graph.yaml.","fix":"Add notify-buyer to workflows/po-approval.graph.yaml where it belongs, or rename the step in code to a declared id.","docs":"https://skill.whisk.run/errors/GRAPH_DRIFT","details":{"function":"po-approval","unexpected":["notify-buyer"],"never_ran":[]}}}
```

## FUNCTIONS_NOT_REGISTERED

Status: - · Surface: deploy (a warning), cli

When: a deploy went live but its functions could not be registered with the workflow engine, so
their crons and events will not start runs. It is a warning on the deploy (`warnings`), not a
failure: the app serves. `details.functions` names each function `whisk.yaml` declares that the
app's code does not serve (the manifest's name and the code's function id differ), or
`details.cause` gives the engine's error when the app's function route did not answer (the SDK
route not mounted, or the app erroring on it).

Fix: Make each name in `whisk.yaml` match the id the code gives the function (`createFunction`
or its equivalent), and check the app serves the SDK's route; `whisk doctor` compares the names.
Then run `whisk deploy` again, which registers the functions afresh.

```json
{"error":{"code":"FUNCTIONS_NOT_REGISTERED","message":"whisk.yaml declares nightly-report, which the app's code does not serve under that name, so it never runs.","fix":"Make each name under functions in whisk.yaml the id the code gives the function (createFunction's id, fn_id, the ID option), then deploy again.","details":{"functions":["nightly-report"]},"docs":"https://skill.whisk.run/errors/FUNCTIONS_NOT_REGISTERED"}}
```

## CALLER_NOT_ACCEPTED

Status: 403 · Surface: edge, deploy (a warning), cli

When: an app calls another app of the business that does not accept it. A call passes when a
person of the business has linked the two apps (`whisk link <caller> <target>`, or the app links
on the business's Approvals page), or when both sides say so in `whisk.yaml`: the caller lists the
target under `calls`, and the target's `whisk.yaml` in force lists the caller under
`accepted_callers`. A deploy whose `calls` names an app that does not accept it goes live with
this warning, `details.targets` naming each such app; `whisk doctor` reports the same as `W121`.
A call to such an app is refused at the edge with this code. A link takes effect at once, with no
deploy of either app, and so does removing it.

Fix: Link the apps with `whisk link <caller> <target>`. A person of the business approves the link
once, and the calls pass at once. Or add the caller under `accepted_callers` in the target's
`whisk.yaml` and deploy it. If the call is not meant to happen, remove the target from the
caller's `calls`.

```json
{"error":{"code":"CALLER_NOT_ACCEPTED","message":"orders does not accept calls from website, so website's calls to it are refused.","fix":"Link the apps with whisk link website orders: a person of the business approves the link once and the calls pass at once, with no deploy. Or add website under accepted_callers in the whisk.yaml of orders (accepted_callers: [website]) and deploy it. If the call is not meant to happen, remove it from website's calls.","docs":"https://skill.whisk.run/errors/CALLER_NOT_ACCEPTED","details":{"caller":"website","targets":["orders"],"line":"accepted_callers: [website]"}}}
```

## ACCEPTED_CALLERS_MISSING

Status: - · Surface: deploy (a warning), cli

When: other apps of the business call this app only because they called it before apps had to
accept their callers, and this app's `whisk.yaml` has no `accepted_callers` line. Those calls
still work for this platform release (the call bridge), and stop when it
ends. A production deploy goes live with this warning; `details.callers` names the apps and
`details.line` the line to add. `whisk doctor` reports the same as `W120`. Once the app declares
`accepted_callers`, only the apps it lists may call it, whether or not they called it before.

Fix: Add `accepted_callers` naming the apps that should call this app to its `whisk.yaml` and
deploy. List only the callers you expect; leaving one out refuses its calls.

```json
{"error":{"code":"ACCEPTED_CALLERS_MISSING","message":"website calls orders only because the call was made before apps had to accept their callers; the whisk.yaml of orders has no accepted_callers line.","fix":"Add accepted_callers: [website] to the whisk.yaml of orders and deploy, listing only the apps that should call it. This platform release is the last that accepts these calls without the line.","docs":"https://skill.whisk.run/errors/ACCEPTED_CALLERS_MISSING","details":{"callers":["website"],"line":"accepted_callers: [website]"}}}
```

## PACKAGE_MALICIOUS

Status: - · Surface: deploy, cli

When: one of the commit's lockfiles names a package version on the OpenSSF list of known
malicious packages (an osv.dev advisory whose id starts `MAL-`). Whisk checks the lockfiles on
every deploy, on every plan, before the build, so the deploy stopped before any step installed
or ran the package, and the previous deploy is still live. `details.packages` names each one
(`package`, `ecosystem`, `version`, `path` of the lockfile, `advisory`, `url`), at most 10, and
`details.count` how many there are. An `osv-scanner.toml` in the repository does not change
this check.

Fix: Remove each package in `details.packages` from the app's dependencies and its lockfile, along
with whatever brought it in, then deploy again. Do not install it anywhere to look at it. If it was
ever installed, on a laptop, in CI or in an earlier build, treat every secret that machine or the
app could read as exposed: ask the human to set new values for the app's secrets and to rotate any
token that was on that machine.

```json
{"error":{"code":"PACKAGE_MALICIOUS","message":"flatmap-stream 0.1.1 in package-lock.json (MAL-2025-20690) is a known malicious package, so Whisk stopped this deploy before building it.","fix":"Remove each package in details.packages from the app's dependencies and its lockfile, along with whatever brought it in, then deploy again. Do not install it anywhere to look at it. If it was ever installed, on a laptop, in CI or in an earlier build, treat every secret that machine or the app could read as exposed: ask the human to set new values for the app's secrets and to rotate any token that was on that machine.","docs":"https://skill.whisk.run/errors/PACKAGE_MALICIOUS","details":{"build_id":"01J9","fault":"app","count":1,"packages":[{"package":"flatmap-stream","ecosystem":"npm","version":"0.1.1","path":"package-lock.json","advisory":"MAL-2025-20690","url":"https://osv.dev/vulnerability/MAL-2025-20690"}]}}}
```

## CODE_MALWARE

Status: - · Surface: deploy, cli

When: a file in the commit matches a known malware signature. Whisk scans every deploy's code
while it builds, on every plan, and stops the deploy before it goes live, so the previous deploy
is still live. `details.signature` names the signature and `details.commit` the commit.

Fix: Find the file that matches and remove it from the repository, along with whatever added it,
then commit and deploy again. If you did not write it, treat the machine that wrote the commit as
compromised: ask the human to rotate the app's secrets and any token that machine held.

```json
{"error":{"code":"CODE_MALWARE","message":"Commit 4f2a9c1 has a file that matches known malware (Php.Webshell.Generic).","fix":"Find the file that matches and remove it from the repository, along with whatever added it, then commit and deploy again. If you did not write it, treat the machine that wrote the commit as compromised: ask the human to rotate the app's secrets and any token that machine held.","docs":"https://skill.whisk.run/errors/CODE_MALWARE","details":{"build_id":"01J9","fault":"app","commit":"4f2a9c1e","signature":"Php.Webshell.Generic"}}}
```

## PACKAGE_CHECK_FAILED

Status: - · Surface: deploy

When: the check every deploy runs before its build, for known malicious packages in the commit's
lockfiles, did not finish: the builder or osv.dev did not answer, both tries ran out of time, or
the report could not be read. Nothing says the lockfiles are safe to install, so the deploy
stopped before any build step ran, and the previous deploy is still live. A deploy carries it as
`details.cause_code` of `PLATFORM_DEPLOY_FAILED`, with `details.cause` saying why; the
platform's team is told.

Fix: Do not change the code. Run `whisk deploy` again; if it stops the same way, wait a few
minutes and run it again.

```json
{"error":{"code":"PACKAGE_CHECK_FAILED","message":"The check for malicious packages did not finish (2 tries, the last: it took longer than 2m30s), so nothing was built.","fix":"Run whisk deploy again; if it stops the same way, wait a few minutes and run it again.","docs":"https://skill.whisk.run/errors/PACKAGE_CHECK_FAILED","details":{"build_id":"01J9","fault":"platform"}}}
```

## SECURITY_FIX_READY

Status: - · Surface: deploy, api, dashboard

When: a security fix Whisk built of the live commit, on a base image that clears known security
problems, is waiting at `blocked` from before Whisk put such fixes live itself. Whisk deploys it at
its next check of the live app, unless another deploy is going live. `details.build_id` is the new
build and `details.fixes` the problems it clears.

Fix: Nothing needs doing. To apply it now, run `whisk deploy --build <build_id>`, which deploys that
build as it is.

```json
{"error":{"code":"SECURITY_FIX_READY","message":"A security fix for crm is ready: its live code built again on a base image that fixes 2 known security problems.","fix":"Apply it at https://whisk.run/o/acme/apps/crm, or run whisk deploy --build 01JA2. Nothing changes until it is applied.","docs":"https://skill.whisk.run/errors/SECURITY_FIX_READY","details":{"build_id":"01JA2","fixes":[{"id":"CVE-2026-1234","package":"openssl","version":"3.0.13-r0","fixed":"3.0.15-r1","severity":"high","where":"image","tool":"trivy","reach":"unknown"}],"url":"https://whisk.run/o/acme/apps/crm"}}}
```

## PACKAGE_LOOKALIKE

Status: - · Surface: deploy (a warning), cli

When: the deploy went live, but a package one of its lockfiles names looks like a popular
package's name and is not popular itself: one letter added or missing, two neighbouring letters
swapped, a look-alike character (`0` for `o`, `1` for `l`), only the separators different
(`crossenv` for `cross-env`), or an npm scope joined into the name (`babel-core` for
`@babel/core`). That is how typo-squatted packages get in. It is a warning on the deploy
(`warnings`), not a failure: the name may be a real package of its own. `details.packages` names
each one (`package`, `ecosystem`, `version`, `path`, `like`, `why`), at most 10, and
`details.count` how many there are.

Fix: Check each package in `details.packages` is the one you meant. If it is a typo, put the
popular package in its place, update the lockfile and deploy again, and since the look-alike may
already have run on a laptop or in an earlier build, set new values for the app's secrets. If the
name is right, nothing needs doing.

```json
{"error":{"code":"PACKAGE_LOOKALIKE","message":"expresss 4.18.2 in package-lock.json looks like the popular package express (one letter added) and is not popular itself; check it is the package you meant.","fix":"Check each package in details.packages is the one you meant. If it is a typo, put the popular package in its place, update the lockfile and deploy again, and since the look-alike may already have run on a laptop or in an earlier build, set new values for the app's secrets. If the name is right, nothing needs doing.","details":{"count":1,"packages":[{"package":"expresss","ecosystem":"npm","version":"4.18.2","path":"package-lock.json","like":"express","why":"one letter added"}]},"docs":"https://skill.whisk.run/errors/PACKAGE_LOOKALIKE"}}
```

## PACKAGE_TOO_NEW

Status: - · Surface: deploy, cli

When: a package version the deploy adds was published under 7 days ago. New releases wait a week, since a poisoned release is usually found and pulled within that time. `details.package` names it, `details.settle` the newest version of its series old enough to deploy, and `details.ready` when it can deploy itself.

Fix: Run `whisk packages settle` to move each back to the newest version published at least 7 days ago, then commit the lockfile. Only when a newer version fixes a security hole that cannot wait, add a file under .whisk/new-packages/ with the line `NAME@VERSION why it cannot wait`.

```json
{"error":{"code":"PACKAGE_TOO_NEW","message":"npm vite@8.4.0 in package-lock.json was published 2026-11-26T10:59:36Z, under 7 days ago.","fix":"Run `whisk packages settle` to move each back to the newest version published at least 7 days ago, then commit the lockfile. Only when a newer version fixes a security hole that cannot wait, add a file under .whisk/new-packages/ with the line `NAME@VERSION why it cannot wait`.","details":{"package":{"ecosystem":"npm","name":"vite","version":"8.4.0","lockfile":"package-lock.json"},"published":"2026-11-26T10:59:36Z","ready":"2026-12-03T10:59:36Z","settle":"8.3.2"},"docs":"https://skill.whisk.run/errors/PACKAGE_TOO_NEW"}}
```

## SCAN_FIX_FAILED

Status: - · Surface: cli

When: `whisk scan --fix` could not move a package: there is no finished check of the app's
packages to fix from, a package manager's command failed (`details.command`, in `details.dir`), or
a lockfile could not be read back after it.

Fix: Fix what the package manager says, or move the package by hand, then run `whisk scan --fix`
again. With no finished check, run `whisk scan --now --fix`.

```json
{"error":{"code":"SCAN_FIX_FAILED","message":"go get golang.org/x/crypto@v0.52.0 in . failed: go: golang.org/x/crypto@v0.52.0 requires go >= 1.25.0 (running go 1.24.13; GOTOOLCHAIN=local)","fix":"Fix what the package manager says, or move the package by hand, then run whisk scan --fix again.","docs":"https://skill.whisk.run/errors/SCAN_FIX_FAILED","details":{"dir":".","command":["go","get","golang.org/x/crypto@v0.52.0"]}}}
```

## PACKAGE_SOURCE_UNTRUSTED

Status: - · Surface: deploy, cli

When: a package the deploy adds installs from a git repository, a URL or a path instead of its registry.

Fix: Install it from its registry instead and commit the lockfile, or copy its code into the repository as your own.

```json
{"error":{"code":"PACKAGE_SOURCE_UNTRUSTED","message":"npm evil@1.0.0 in package-lock.json is fetched from https://example.com/evil.tgz instead of the registry.","fix":"Install it from its registry instead and commit the lockfile, or copy its code into the repository as your own.","details":{"package":{"ecosystem":"npm","name":"evil","version":"1.0.0","lockfile":"package-lock.json","source":"https://example.com/evil.tgz"}},"docs":"https://skill.whisk.run/errors/PACKAGE_SOURCE_UNTRUSTED"}}
```

## PACKAGE_UNVERIFIED

Status: - · Surface: deploy, cli

When: an npm package the deploy adds has no integrity hash in package-lock.json.

Fix: Delete the package's entry from package-lock.json, run npm install and commit the lockfile.

```json
{"error":{"code":"PACKAGE_UNVERIFIED","message":"npm left-pad@1.3.0 in package-lock.json has no integrity hash.","fix":"Delete the package's entry from package-lock.json, run npm install and commit the lockfile.","details":{"package":{"ecosystem":"npm","name":"left-pad","version":"1.3.0","lockfile":"package-lock.json","no_hash":true}},"docs":"https://skill.whisk.run/errors/PACKAGE_UNVERIFIED"}}
```

## PACKAGE_AGE_UNKNOWN

Status: - · Surface: deploy, cli

When: the registry could not say when a package version the deploy adds was published.

Fix: Deploy again. If the registry still does not list the version, pick one it does list, published at least 7 days ago.

```json
{"error":{"code":"PACKAGE_AGE_UNKNOWN","message":"npm left-pad@9.9.9 in package-lock.json: the npm registry lists no version 9.9.9 of left-pad.","fix":"Deploy again. If the registry still does not list the version, pick one it does list, published at least 7 days ago.","details":{"package":{"ecosystem":"npm","name":"left-pad","version":"9.9.9","lockfile":"package-lock.json"}},"docs":"https://skill.whisk.run/errors/PACKAGE_AGE_UNKNOWN"}}
```

## FUNCTION_NOT_LIVE

Status: 409 · Surface: api, cli

When: `whisk cron run` (or `POST /orgs/:org/apps/:app/cron/:function/run`) named a cron function
that cannot run yet. `details.reason` says why: `not_deployed` (no deploy of the app has gone
live, so nothing serves the function), `app_stopped` (the app's container stopped and the
platform marked it broken), `not_registered` (the workflow engine does not yet hold the function
with the trigger `whisk cron run` sends, which it gains moments after traffic switches or when
the platform re-registers the app), or `too_many_triggers` (the function already has the
engine's most triggers, 10, so there is no room for that one). No run was started.

Fix: For `not_deployed`, push and wait for `whisk deploy` to report it live. For `app_stopped`,
read why with `whisk logs`, push a fix or run `whisk deploy`. For `not_registered`, wait a minute
and run it again; if it persists, push again, since a deploy registers the function afresh. For
`too_many_triggers`, remove one trigger from the function and push. Then run
`whisk cron run <function>` again.

```json
{"error":{"code":"FUNCTION_NOT_LIVE","message":"nightly-margin cannot run yet: no deploy of crm has gone live.","fix":"Push with whisk deploy and wait for it to go live, then run whisk cron run nightly-margin again.","docs":"https://skill.whisk.run/errors/FUNCTION_NOT_LIVE","details":{"app":"crm","function":"nightly-margin","reason":"not_deployed"}}}
```

## APP_NOT_LIVE

Status: 409 · Surface: api, cli

When: something that reads the app's live production deploy was asked of an app that has none,
such as `whisk scan --now` (or `POST /orgs/:org/apps/:app/packages/scan`) before the app's first
production deploy went live. Nothing was started.

Fix: Run `whisk deploy` and wait for it to report live, then ask again.

```json
{"error":{"code":"APP_NOT_LIVE","message":"crm has no live production deploy to check.","fix":"Run whisk deploy and wait for it to report live, then ask again.","docs":"https://skill.whisk.run/errors/APP_NOT_LIVE","details":{"app":"crm"}}}
```

## DOMAIN_UNVERIFIED

Status: 409 · Surface: api, cli

When: a custom domain's DNS records are not in place yet. The TXT proves ownership; the CNAME
routes traffic. A bare domain such as `acme.example`, which cannot have a CNAME, uses A and AAAA
records to `details.addresses` instead. `details.missing` lists `TXT`, `CNAME` (meaning the
name does not point at the app either way), or both.

Fix: Create the records in `details.records` at the DNS provider, wait for propagation, and
run `whisk domains verify <hostname>`. An app verifying with its own service token shows its
customer `details.records` and calls `POST .../domains/<id>/verify` again later.

```json
{"error":{"code":"DOMAIN_UNVERIFIED","message":"jobs.acme.example is not verified: the TXT record was not found yet.","fix":"Add TXT _whisk-verify.jobs.acme.example = whisk-verify-9f3c and CNAME jobs.acme.example -> job-tracker.acme.whisk.page (for a bare domain like example.com, which cannot have a CNAME, an ALIAS, ANAME or flattened CNAME to domains.whisk.page where the DNS host offers one, else A or AAAA records to 95.217.38.236), wait for DNS to update, then run whisk domains verify jobs.acme.example.","docs":"https://skill.whisk.run/errors/DOMAIN_UNVERIFIED","details":{"hostname":"jobs.acme.example","records":[{"type":"TXT","name":"_whisk-verify.jobs.acme.example","value":"whisk-verify-9f3c"},{"type":"CNAME","name":"jobs.acme.example","value":"job-tracker.acme.whisk.page"}],"addresses":["95.217.38.236"],"missing":["TXT"]}}}
```

## SSO_DOMAIN_UNVERIFIED

Status: 409 · Surface: api

When: SSO was enabled for an email domain whose TXT record is not in place yet. Company sign-in
takes over every email at the domain, so the org must show it holds the domain first.

Fix: Create the record in `details.records` at the DNS provider, wait for propagation, and save
the SSO settings again.

```json
{"error":{"code":"SSO_DOMAIN_UNVERIFIED","message":"acme.example is not verified for company sign-in: the TXT record was not found.","fix":"Add TXT _whisk-sso.acme.example = whisk-sso-4b1e9c, then save the SSO settings again at https://whisk.run/o/acme/settings.","docs":"https://skill.whisk.run/errors/SSO_DOMAIN_UNVERIFIED","details":{"domain":"acme.example","records":[{"type":"TXT","name":"_whisk-sso.acme.example","value":"whisk-sso-4b1e9c"}]}}}
```

## DOMAIN_TAKEN

Status: 409 · Surface: api, cli

When: the hostname is already attached to another app, possibly in another org, or is an app's
address on another business's own domain, or a business domain is already another business's,
or an email domain is already used for company sign-in by another org (`details.kind` is `sso`).

Fix: Remove it from the other app first, or use a different hostname. If another org holds
your domain, contact support with proof of ownership.

```json
{"error":{"code":"DOMAIN_TAKEN","message":"jobs.acme.example is already attached to another app.","fix":"Run whisk domains remove jobs.acme.example on the app that holds it, or choose another hostname. Contact support@whisk.run if you own the domain and do not control that app.","docs":"https://skill.whisk.run/errors/DOMAIN_TAKEN","details":{"hostname":"jobs.acme.example"}}}
```

## PLAN_LIMIT_DOMAINS

Status: 402 · Surface: api, cli

When: adding a custom domain would give the app more than its plan allows one app
(`custom_domains_per_app`: Starter 25, Team 100, Business 500), counting every custom
domain of the app, verified or not, whoever added it. `details.limit` is the plan's number and
`details.current` how many the app holds.

Fix: Remove a domain nobody uses any more by its id (`DELETE .../domains/<id>`, or `whisk
domains remove <hostname>`), such as one whose records were never created, or ask an owner to
upgrade the plan.

```json
{"error":{"code":"PLAN_LIMIT_DOMAINS","message":"The Starter plan allows 25 custom domains on one app and results has 25.","fix":"Remove a domain nobody uses any more by its id, such as one whose records were never created, or ask an owner to upgrade at https://whisk.run/o/acme/billing.","docs":"https://skill.whisk.run/errors/PLAN_LIMIT_DOMAINS","details":{"limit":25,"current":25,"plan":"starter"}}}
```

## DOMAIN_ADDED_BY_TEAM

Status: 403 · Surface: api

When: an app's own service token tried to remove a custom domain the business's people or their
agents added (`added_by: team`). The app's token removes only the domains it added itself, so
the business's own names stay out of reach of the app's code. `details.domain_id` names the
domain.

Fix: Leave it, or have a person with deploy rights remove it with `whisk domains remove
<hostname>` or from the app's Domains page.

```json
{"error":{"code":"DOMAIN_ADDED_BY_TEAM","message":"results.acme.example was added by the business's team, so the app's own token cannot remove it.","fix":"Leave it, or have a person with deploy rights remove it with whisk domains remove results.acme.example.","docs":"https://skill.whisk.run/errors/DOMAIN_ADDED_BY_TEAM","details":{"domain_id":"01J9ZQ4X7T8V2M5N6P3R1S0W9Y","hostname":"results.acme.example"}}}
```

## ORG_DOMAIN_EXISTS

Status: 409 · Surface: api, cli

When: the business already has its own domain (every app at `<app>.<domain>`); a business has
one. `details.domain` is the one it has.

Fix: Keep using it, or have an owner or admin remove it in the dashboard (Settings, Your
domain) and add the new one.

```json
{"error":{"code":"ORG_DOMAIN_EXISTS","message":"This business already uses acme.example.","fix":"Remove it first (owner, in the dashboard), then add the new one.","docs":"https://skill.whisk.run/errors/ORG_DOMAIN_EXISTS","details":{"domain":"acme.example"}}}
```

## DNS_HOSTING_OFF

Status: 503 · Surface: api, cli

When: Whisk cannot run a domain's DNS just now: its DNS host is not set up or did not answer. Nothing was changed.

Fix: Retry later, or keep the DNS where it is and add the records the business domain shows by hand.

```json
{"error":{"code":"DNS_HOSTING_OFF","message":"Whisk cannot run DNS for acme.example just now.","fix":"Retry in an hour, or add the records shown under Settings, Your domain at your DNS provider.","docs":"https://skill.whisk.run/errors/DNS_HOSTING_OFF","details":{"domain":"acme.example"}}}
```

## DNS_HOSTING_FULL

Status: 503 · Surface: api, cli

When: Whisk's DNS host takes no new domains until more of the ones waiting for their nameservers switch. Nothing was made.

Fix: Retry tomorrow, or keep the DNS where it is and add the records the business domain shows by hand.

```json
{"error":{"code":"DNS_HOSTING_FULL","message":"Whisk cannot take on the DNS for acme.example today.","fix":"Retry tomorrow, or add the records shown under Settings, Your domain at your DNS provider.","docs":"https://skill.whisk.run/errors/DNS_HOSTING_FULL","details":{"domain":"acme.example"}}}
```

## DNS_ZONE_NEEDS_DOMAIN

Status: 409 · Surface: api, cli

When: the business asked Whisk to run its DNS but has no domain of its own yet.

Fix: Add the business's domain first (Settings, Your domain, or POST /v1/orgs/{org}/domains), then ask again.

```json
{"error":{"code":"DNS_ZONE_NEEDS_DOMAIN","message":"This business has no domain for Whisk to run DNS for.","fix":"Add your domain under Settings, Your domain, then try again.","docs":"https://skill.whisk.run/errors/DNS_ZONE_NEEDS_DOMAIN","details":{}}}
```

## DNS_ZONE_EXISTS

Status: 409 · Surface: api, cli

When: Whisk already runs DNS for this business, or another business on Whisk has the same domain's DNS with Whisk.

Fix: Use the DNS Whisk already runs (GET /v1/orgs/{org}/dns); for another business's domain, ask that business to stop it first.

```json
{"error":{"code":"DNS_ZONE_EXISTS","message":"Whisk already runs DNS for acme.example.","fix":"Open Settings, Your domain, DNS to see its records.","docs":"https://skill.whisk.run/errors/DNS_ZONE_EXISTS","details":{"domain":"acme.example"}}}
```

## DNS_ZONE_SERVING

Status: 409 · Surface: api, cli

When: the domain's nameservers point at Whisk, so removing its DNS, or the business domain it serves, would take the domain offline.

Fix: Download the records (GET /v1/orgs/{org}/dns/export), set them up at the new DNS host, point the domain's nameservers there, then remove it once Whisk sees the move (a day or two).

```json
{"error":{"code":"DNS_ZONE_SERVING","message":"acme.example's nameservers still point at Whisk, so its DNS cannot be removed.","fix":"Download the zone file, set up the records at your new DNS host, point the nameservers there, then remove it once Whisk sees the move.","docs":"https://skill.whisk.run/errors/DNS_ZONE_SERVING","details":{"domain":"acme.example","name_servers":["ada.ns.cloudflare.com","bob.ns.cloudflare.com"]}}}
```

## DNS_ZONE_FULL

Status: 409 · Surface: api, cli

When: the zone holds the most records its DNS host keeps (200).

Fix: Delete records the domain no longer uses, then add the new one.

```json
{"error":{"code":"DNS_ZONE_FULL","message":"acme.example holds 200 records, the most it can.","fix":"Delete records you no longer use, then add this one.","docs":"https://skill.whisk.run/errors/DNS_ZONE_FULL","details":{"domain":"acme.example","limit":200}}}
```

## DNS_RECORD_REFUSED

Status: 422 · Surface: api, cli

When: a record asked for in a zone Whisk runs cannot be kept: an unknown type, a name outside the zone, a value the type cannot hold, a TTL out of range, or a name that answers for the business's apps, whose records Whisk keeps (`details.reason` is type, name, content, ttl or locked).

Fix: Follow the error's fix: use a supported type, a name in the zone, a valid value, or another name than the apps'.

```json
{"error":{"code":"DNS_RECORD_REFUSED","message":"shop.acme.example answers for your apps, so Whisk keeps its A record.","fix":"Use another name, or remove the app's domain first.","docs":"https://skill.whisk.run/errors/DNS_RECORD_REFUSED","details":{"reason":"locked","type":"A","name":"shop.acme.example"}}}
```

## DOMAIN_UNAVAILABLE

Status: 409 · Surface: api, cli

When: the name picked for the domain a plan includes cannot be registered now: someone holds it, it is a premium name, it does not end in .com, or it costs more than Whisk registers.

Fix: Pick one of the names offered, or check another.

```json
{"error":{"code":"DOMAIN_UNAVAILABLE","message":"acmeapps.com cannot be registered.","fix":"Pick one of the names offered, or check another.","docs":"https://skill.whisk.run/errors/DOMAIN_UNAVAILABLE","details":{"domain":"acmeapps.com"}}}
```

## REGISTRAR_UNAVAILABLE

Status: 503 · Surface: api, cli

When: Whisk cannot reach the registrar it registers included domains with, or none is set up.

Fix: Retry in an hour.

```json
{"error":{"code":"REGISTRAR_UNAVAILABLE","message":"Whisk cannot register domains just now.","fix":"Retry in an hour.","docs":"https://skill.whisk.run/errors/REGISTRAR_UNAVAILABLE","details":{}}}
```

## DOMAIN_ALREADY_PICKED

Status: 409 · Surface: api, cli

When: the business already holds the domain its plan includes, which is one per business.

Fix: Use the domain it holds.

```json
{"error":{"code":"DOMAIN_ALREADY_PICKED","message":"This business already has acmeapps.com.","fix":"Use acmeapps.com; a plan includes one domain.","docs":"https://skill.whisk.run/errors/DOMAIN_ALREADY_PICKED","details":{"domain":"acmeapps.com"}}}
```

## BOUGHT_DOMAIN_IN_USE

Status: 409 · Surface: api, cli

When: removing the business's domain, or the DNS Whisk runs for it, while it is the domain the plan includes, which Whisk keeps set up for as long as the business holds it.

Fix: Transfer the domain out first, then remove it once it has moved.

```json
{"error":{"code":"BOUGHT_DOMAIN_IN_USE","message":"acmeapps.com is the domain your plan includes, so Whisk keeps it set up.","fix":"Transfer it out under Settings, Your domain, then remove it once it has moved.","docs":"https://skill.whisk.run/errors/BOUGHT_DOMAIN_IN_USE","details":{"domain":"acmeapps.com"}}}
```

## DOMAIN_TRANSFER_REFUSED

Status: 409 · Surface: api, cli

When: a transfer out was asked for a domain that cannot move yet: it was registered less than 60 days ago, its transfer was already asked for, or the business does not hold it (`details.reason` is too_new, asked or not_held).

Fix: Ask again from the date given, or wait for the transfer code already on its way.

```json
{"error":{"code":"DOMAIN_TRANSFER_REFUSED","message":"acmeapps.com can move to another registrar from February 3, 2027.","fix":"Ask again from February 3, 2027.","docs":"https://skill.whisk.run/errors/DOMAIN_TRANSFER_REFUSED","details":{"domain":"acmeapps.com","reason":"too_new"}}}
```

## EMAIL_DOMAIN_UNVERIFIED

Status: 403 · Surface: api

When: `from` in an email send names a domain the org has not verified. A send without `from`
goes from Whisk's shared address and never answers this.

Fix: Leave `from` out to send from Whisk's address, send from a verified domain, or ask an owner
to add and verify the domain in the dashboard (the DNS records are shown there).

```json
{"error":{"code":"EMAIL_DOMAIN_UNVERIFIED","message":"acme.example is not a verified sending domain for acme.","fix":"Leave from out to send from Whisk's address, send from a verified domain, or ask an owner to verify acme.example at https://whisk.run/o/acme/settings.","docs":"https://skill.whisk.run/errors/EMAIL_DOMAIN_UNVERIFIED","details":{"from":"noreply@acme.example","verified":["mail.acme.example"]}}}
```

## EMAIL_PAUSED

Status: 403 · Surface: api

When: the org's sending is paused because its bounce or complaint rate crossed the threshold.
Owners were notified.

Fix: Stop sending to addresses that bounced, then ask an owner to request a resume from the
email settings page.

```json
{"error":{"code":"EMAIL_PAUSED","message":"Sending for acme is paused: the bounce rate over the last 24 hours was 7.2%.","fix":"Remove bouncing addresses from your lists, then ask an owner to resume sending at https://whisk.run/o/acme/settings.","docs":"https://skill.whisk.run/errors/EMAIL_PAUSED","details":{"domain":"mail.acme.example"}}}
```

## EMAIL_ATTACHMENT_INVALID

Status: 400 · Surface: api

When: an email send's `attachments` cannot be used as written: more than 10 files, an entry with
no `filename` or one holding a path or a line break, neither or both of `content` and
`storage_key`, `content` that is not base64 or is empty, a `content_type` that is not
`type/subtype`, a `content_id` on a file that is not an image, a `content_id` the HTML never shows
as `cid:<content_id>` or one used twice, or a `cid:` in the HTML that no attachment carries.
`details.attachment` is the entry's index.

Fix: Do what `fix` says for that entry: each attachment is `{filename, content_type, content}` or
`{filename, content_type, storage_key}`, with `content_id` only on an image the HTML shows with
`<img src="cid:<content_id>">`.

```json
{"error":{"code":"EMAIL_ATTACHMENT_INVALID","message":"Attachment logo.png has content_id logo, and the HTML never shows cid:logo.","fix":"Show it with <img src=\"cid:logo\">, or leave content_id out to attach the file.","docs":"https://skill.whisk.run/errors/EMAIL_ATTACHMENT_INVALID","details":{"attachment":1,"filename":"logo.png","content_id":"logo"}}}
```

## EMAIL_ATTACHMENT_TOO_LARGE

Status: 413 · Surface: api

When: an email's attachments hold more than 10 MB together, decoded, counting files read from
storage; or the send body is over 16 MB.

Fix: Send smaller files or fewer of them, or put the file in storage and send a link to it
instead of the file.

```json
{"error":{"code":"EMAIL_ATTACHMENT_TOO_LARGE","message":"The attachments hold 12.4 MB together; a message may carry 10.0 MB.","fix":"Send smaller files, fewer of them, or a link to the file in storage instead of the file.","docs":"https://skill.whisk.run/errors/EMAIL_ATTACHMENT_TOO_LARGE","details":{"bytes":13002342,"limit_bytes":10485760}}}
```

## EMAIL_ATTACHMENT_BLOCKED

Status: 422 · Surface: api

When: an email's attachment is a program, script, shortcut, installer or disk image: its name
ends in an extension Gmail refuses (`.exe`, `.js`, `.bat`, `.iso` and the rest of
`mailattach.Blocked`), its `content_type` is a program's, its first bytes are a Windows, Linux or
macOS executable whatever it is called, or it is a ZIP archive naming such a file.

Fix: Send documents, images and data files, not programs. To share a program, put it in storage
and send a link to it.

```json
{"error":{"code":"EMAIL_ATTACHMENT_BLOCKED","message":"Attachment setup.exe cannot be sent: its type, .exe, is a program or script mail servers refuse.","fix":"Send documents, images and data files, not programs. To share a program, put it in storage and send a link to it.","docs":"https://skill.whisk.run/errors/EMAIL_ATTACHMENT_BLOCKED","details":{"attachment":0,"filename":"setup.exe","extension":".exe"}}}
```

## EMAIL_ATTACHMENT_NOT_FOUND

Status: 404 · Surface: api

When: an email's attachment names a `storage_key` that is not under the app's own
`WHISK_STORAGE_PREFIX`, or that the app's storage does not hold (never written, deleted, or
moved to quarantine by the scan).

Fix: Send the object's full key, the app's `WHISK_STORAGE_PREFIX` followed by its name, for a file
the app wrote; or send the file itself as `content`.

```json
{"error":{"code":"EMAIL_ATTACHMENT_NOT_FOUND","message":"Attachment report.pdf names app/01J9ZQ/reports/october.pdf, which is not in this app's storage.","fix":"Send storage_key as the object's full key, the app's WHISK_STORAGE_PREFIX followed by its name, such as app/01J9ZQ/reports/october.pdf.","docs":"https://skill.whisk.run/errors/EMAIL_ATTACHMENT_NOT_FOUND","details":{"attachment":0,"filename":"report.pdf","storage_key":"app/01J9ZQ/reports/october.pdf"}}}
```

## EMAIL_SEND_NOT_FOUND

Status: 404 · Surface: api, cli

When: `GET …/email/sends/<id>` (or `whisk email status <id>`) names an id that is not one of this
app's sends: a typo, an id another app or business sent, or a send older than 30 days, after
which a message's delivery is no longer kept. Under `whisk dev`, an id the local stub did not
take.

Fix: Send the `id` the app's `POST …/email/send` answered, with the token of the app that sent
it, within 30 days of sending.

```json
{"error":{"code":"EMAIL_SEND_NOT_FOUND","message":"crm sent no message with id 4ef9a1b2-0c3d-4e5f-8a9b-1c2d3e4f5a6b in the last 30 days.","fix":"Send the id the app's POST …/email/send answered, with the token of the app that sent it, within 30 days of sending.","docs":"https://skill.whisk.run/errors/EMAIL_SEND_NOT_FOUND","details":{"app":"crm","id":"4ef9a1b2-0c3d-4e5f-8a9b-1c2d3e4f5a6b","kept_days":30}}}
```

## EMAIL_LINK_BLOCKED

Status: 403 · Surface: api

When: the message links to an address a malware or phishing list names, or to an app Whisk is
reviewing. The message is not sent, and nothing else changes: the business is not held.

Fix: Remove the link. If the address is yours and the list is wrong, write to support@whisk.run.

```json
{"error":{"code":"EMAIL_LINK_BLOCKED","message":"The message links to bad.example, which a phishing list names.","fix":"Remove the link. If the address is yours and the list is wrong, write to support@whisk.run.","docs":"https://skill.whisk.run/errors/EMAIL_LINK_BLOCKED","details":{"host":"bad.example"}}}
```

## EMAIL_REPEATED

Status: - · Surface: container (a warning in the app's logs)

When: an app sent the same message (subject and body) to the same person three times within ten
minutes. Every one was sent; the line is written once per message and window. A send that
carries an Idempotency-Key already used is the same message and is not counted.

Fix: If a retry or a job that runs twice sends it, give each send an Idempotency-Key, so a retry
is the same message and goes once.

```json
{"error":{"code":"EMAIL_REPEATED","message":"The email \"Your order\" went to the same person 3 times in 10 minutes. Each was sent.","fix":"If a retry or a job running twice sends it, give each send an Idempotency-Key, so a retry is the same message and goes once.","docs":"https://skill.whisk.run/errors/EMAIL_REPEATED"}}
```

## HELD_EMAIL_NOT_FOUND

Status: 404 · Surface: api, cli

When: `GET …/email/held/<id>` (or `whisk email held <id>`) names a message that is not one this
app's previews held: a typo, another app's, one held more than 7 days ago, or one whose preview is
gone, which takes what it held with it.

Fix: List them with whisk email held; a preview keeps what it held for 7 days, and none once the
preview is gone.

```json
{"error":{"code":"HELD_EMAIL_NOT_FOUND","message":"No held message 01J9ZK3Q8M4V2X7N6P5R1T0W8Y in crm's previews.","fix":"List them with whisk email held; a preview keeps what it held for 7 days, and none once the preview is gone.","docs":"https://skill.whisk.run/errors/HELD_EMAIL_NOT_FOUND","details":{"app":"crm","id":"01J9ZK3Q8M4V2X7N6P5R1T0W8Y"}}}
```

## EMAIL_HELD_IN_PREVIEW

Status: - · Surface: container (a line in the preview's logs), api (the send's `held`)

When: a preview sent email to someone who is not a member of the business. A preview sends only to
the business's members, so that address was left out of the message and nothing went to it; the
send answers it under `held`. A member's plus address (you+test@) is that member's own inbox and is
sent to. Production sends to everyone as usual.

Fix: Open the message the preview kept with whisk email held (the send's `held_id` names it), or
send it to your own address, or to a plus address of it (you+test@) to test a second customer;
it goes to everyone from production.

```json
{"error":{"code":"EMAIL_HELD_IN_PREVIEW","message":"The preview pr-12 held the message to j***@example.com and did not send it there.","fix":"Open the message the preview kept with whisk email held (the send's held_id names it), or send it to your own address, or to a plus address of it (you+test@) to test a second customer; it goes to everyone from production.","docs":"https://skill.whisk.run/errors/EMAIL_HELD_IN_PREVIEW"}}
```

## EMAIL_RATE_LIMITED

Status: 429 · Surface: api

When: the org has sent its daily allowance (on a plan that does not bill past it) or its monthly
allowance, or 100 recipients in a minute; or, when its mail goes out through Whisk's own sending
account, apps together have used 80% of that account's allowance (`shared_day`, `shared_month`:
the rest is kept for sign-in codes) or this business has used its quarter of it (`share_day`,
`share_month`, never fewer than 10). `details.period` names which; `Retry-After` gives the seconds
until the window resets.

Fix: Wait, or ask an owner about a larger allowance. Transactional email should rarely hit
this; a burst usually means a loop.

```json
{"error":{"code":"EMAIL_RATE_LIMITED","message":"acme has sent 1,000 emails today, the plan's daily limit.","fix":"Wait 5h12m for the window to reset, and check for a loop if the volume was unexpected.","docs":"https://skill.whisk.run/errors/EMAIL_RATE_LIMITED","details":{"limit":1000,"sent":1000,"retry_after":18720}}}
```

## PUSH_SUBSCRIPTION_INVALID

Status: 400 · Surface: api

When: `POST …/push/devices` carries a subscription Whisk cannot send to: its endpoint is not an
https address on a browser's push service (Google, Mozilla, Apple, Microsoft), or its `p256dh`
key or `auth` secret is missing or malformed. For a phone or desktop app's device: an `apns`
token that is not hex, a `topic` that is not a bundle id, an `environment` other than
`production` or `sandbox`, an `fcm` token that is not one, or more than one device in a request.

Fix: Send the subscription `PushManager.subscribe` answered, as its `toJSON()` gives it:
`{endpoint, keys: {p256dh, auth}}`. `Whisk.push.enable()` from `/.whisk/push.js` gives it in that
shape. An Apple app sends `{apns: {token, topic, environment}}` with the device token as hex; an
Android app sends `{fcm: {token}}` with the registration token as Firebase gave it.

```json
{"error":{"code":"PUSH_SUBSCRIPTION_INVALID","message":"The subscription's endpoint is not a browser push service.","fix":"Send the subscription PushManager.subscribe answered, as its toJSON() gives it: {endpoint, keys: {p256dh, auth}}.","docs":"https://skill.whisk.run/errors/PUSH_SUBSCRIPTION_INVALID"}}
```

## PUSH_KEYS_MISSING

Status: 409 · Surface: api

When: `POST …/push/devices` names an Apple or Android app's device, and the app has not set the
keys Whisk signs that service's notifications with: `APNS_KEY`, `APNS_KEY_ID` and `APNS_TEAM_ID`
for Apple's push service, `FCM_SERVICE_ACCOUNT` for Firebase Cloud Messaging. A send to a device
whose keys were removed later ends `refused` with the same words.

Fix: Declare the names in `details.names` under `secrets` in whisk.yaml, deploy, and ask an owner
to set them on the app's secrets page: the .p8 key's text, its key id and the team id from the
Apple Developer account, or the Firebase service account's JSON key. Then register the device
again.

```json
{"error":{"code":"PUSH_KEYS_MISSING","message":"The app has no key for Apple's push service, so its notifications cannot be sent to this device.","fix":"Declare APNS_KEY, APNS_KEY_ID, APNS_TEAM_ID under secrets in whisk.yaml, deploy, and ask an owner to set them on the app's secrets page; then register the device again.","docs":"https://skill.whisk.run/errors/PUSH_KEYS_MISSING","details":{"service":"apns","names":["APNS_KEY","APNS_KEY_ID","APNS_TEAM_ID"]}}}
```

## PUSH_TOO_LARGE

Status: 400 · Surface: api

When: a notification's title, body, link, tag, icon and `data` together are more JSON than one
push message carries, about 3.7 KB.

Fix: Send less in `body` and `data`: put an id in `data` and have the page the notification opens
fetch the rest.

```json
{"error":{"code":"PUSH_TOO_LARGE","message":"The notification is 4210 bytes; one may hold 3736.","fix":"Send less in body and data: put an id in data and have the page it opens fetch the rest.","docs":"https://skill.whisk.run/errors/PUSH_TOO_LARGE","details":{"bytes":4210,"limit_bytes":3736}}}
```

## PUSH_RATE_LIMITED

Status: 429 · Surface: api

When: the app has sent notifications to 5,000 devices in the last minute. A burst like this
usually means a loop.

Fix: Send fewer notifications: group what happened into one, and try again in a minute.

```json
{"error":{"code":"PUSH_RATE_LIMITED","message":"crm has sent to 5000 devices in the last minute; an app may send to 5000 a minute.","fix":"Send fewer notifications: group what happened into one, and try again in a minute.","docs":"https://skill.whisk.run/errors/PUSH_RATE_LIMITED","details":{"limit_per_minute":5000,"retry_after_seconds":60}}}
```

## PUSH_SEND_NOT_FOUND

Status: 404 · Surface: api, cli

When: `GET …/push/sends/<id>` (or `whisk push status <id>`) names an id that is not one of this
app's sends: a typo, an id another app sent, or a send older than 7 days, after which a
notification and what became of it are no longer kept.

Fix: Send the `id` the app's `POST …/push/send` answered, with the token of the app that sent
it, within 7 days of sending.

```json
{"error":{"code":"PUSH_SEND_NOT_FOUND","message":"crm sent no notification with id 01JD4M2X8Q7R6S5T4V3W2X1Y0Z in the last 7 days.","fix":"Send the id the app's POST …/push/send answered, with the token of the app that sent it, within 7 days of sending.","docs":"https://skill.whisk.run/errors/PUSH_SEND_NOT_FOUND","details":{"app":"crm","id":"01JD4M2X8Q7R6S5T4V3W2X1Y0Z","kept_days":7}}}
```

## CUSTOMER_INVITE_SENT

Status: 429 · Surface: api

When: a customer's invitation was emailed in the last 24 hours (`POST
/orgs/:org/apps/:app/customers/:id/invite`). `Retry-After` gives the seconds until it may be
sent again.

Fix: Wait, or copy the invite link and send it yourself. Email an invitation when a person asks
for one, never on a schedule.

```json
{"error":{"code":"CUSTOMER_INVITE_SENT","message":"bo@example.com's invitation was emailed in the last day.","fix":"Wait 22h0m0s before sending it again, or copy the invite link and send it yourself.","docs":"https://skill.whisk.run/errors/CUSTOMER_INVITE_SENT","details":{"customer":"01J9Z3M4","retry_after":79200}}}
```

## CDN_UNAVAILABLE

Status: 503 · Surface: api, cli, dashboard

When: an app's CDN was turned on (`PUT /orgs/:org/apps/:app/cdn {"on": true}`) on a platform with
no CDN provider set up yet.

Fix: Leave the CDN off for now; the app keeps being served directly. Try again once the
platform's team has set the CDN up.

```json
{"error":{"code":"CDN_UNAVAILABLE","message":"The CDN is not set up on this platform yet.","fix":"Leave the CDN off for now; the app keeps being served directly. Try again once the platform's team has set the CDN up.","docs":"https://skill.whisk.run/errors/CDN_UNAVAILABLE","details":{}}}
```

## GITHUB_NOT_SET_UP

Status: 503 · Surface: api, cli, dashboard

When: an app's copy on GitHub was asked for on a platform where Whisk's GitHub App is not set up
yet.

Fix: Nothing to change in the app. Apps run as before without GitHub; the platform's team sets
the App up.

```json
{"error":{"code":"GITHUB_NOT_SET_UP","message":"Copying apps to GitHub is not available on this platform yet.","fix":"Whisk's GitHub App has to be set up on this platform first.","docs":"https://skill.whisk.run/errors/GITHUB_NOT_SET_UP"}}
```

## GITHUB_NOT_INSTALLED

Status: 409 · Surface: api, cli, dashboard

When: an app was linked to a GitHub repository, but Whisk is not installed on any GitHub account
of the business yet.

Fix: An owner or admin chooses Connect GitHub in the app's settings and installs Whisk on the
GitHub account that holds the repository, then links it.

```json
{"error":{"code":"GITHUB_NOT_INSTALLED","message":"Whisk is not installed on any GitHub account of this business yet.","fix":"An owner or admin chooses Connect GitHub in the app's settings and installs Whisk on the account that holds the repository.","docs":"https://skill.whisk.run/errors/GITHUB_NOT_INSTALLED"}}
```

## GITHUB_INSTALLATION_UNVERIFIED

Status: 403 · Surface: dashboard

When: GitHub sent a person back from installing Whisk, but their own GitHub account cannot see
the installation named, so it may not be theirs to connect.

Fix: Start again from Connect GitHub in Whisk, signed in to GitHub as someone who can manage the
account Whisk is installed on.

```json
{"error":{"code":"GITHUB_INSTALLATION_UNVERIFIED","message":"Your GitHub account cannot see that installation of Whisk.","fix":"Install Whisk on GitHub from the app's settings in Whisk, signed in to GitHub as someone who can manage that account.","docs":"https://skill.whisk.run/errors/GITHUB_INSTALLATION_UNVERIFIED","details":{"installation_id":51234567}}}
```

## GITHUB_INSTALLATION_TAKEN

Status: 409 · Surface: dashboard

When: the GitHub account Whisk was installed on is already connected to another business on
Whisk.

Fix: Use another GitHub account or organization, or remove the connection from the other
business first.

```json
{"error":{"code":"GITHUB_INSTALLATION_TAKEN","message":"That GitHub account is already connected to another business on Whisk.","fix":"Use another GitHub account or organization, or remove the connection from the other business first.","docs":"https://skill.whisk.run/errors/GITHUB_INSTALLATION_TAKEN","details":{"account":"acme"}}}
```

## GITHUB_REPO_UNAVAILABLE

Status: 422 · Surface: api, cli, dashboard

When: the repository to link does not exist, or none of the business's installations of Whisk
on GitHub may reach it.

Fix: Check the name, add the repository to Whisk's installation on GitHub (the app's settings
link to the page), then link again.

```json
{"error":{"code":"GITHUB_REPO_UNAVAILABLE","message":"Whisk cannot reach acme/crm on GitHub.","fix":"Check the name, and add the repository to Whisk's installation on GitHub (the app's settings link to the page), then link again.","docs":"https://skill.whisk.run/errors/GITHUB_REPO_UNAVAILABLE","details":{"repo":"acme/crm"}}}
```

## GITHUB_REPO_TAKEN

Status: 409 · Surface: api, cli, dashboard

When: the repository is already linked to another app.

Fix: Pick another repository, or unlink it from the other app first.

```json
{"error":{"code":"GITHUB_REPO_TAKEN","message":"acme/crm is already linked to the app crm.","fix":"Pick another repository, or unlink it from crm first.","docs":"https://skill.whisk.run/errors/GITHUB_REPO_TAKEN","details":{"repo":"acme/crm","app":"crm"}}}
```

## GITHUB_REPO_NOT_EMPTY

Status: 409 · Surface: api, cli, dashboard

When: the repository already holds code that shares no history with the app, so linking would
mix two unrelated projects.

Fix: Link an empty repository (created on GitHub without a README), or one that already holds
this app's code.

```json
{"error":{"code":"GITHUB_REPO_NOT_EMPTY","message":"acme/website already holds other code.","fix":"Link an empty repository (create one on GitHub without a README), or one that already holds this app's code.","docs":"https://skill.whisk.run/errors/GITHUB_REPO_NOT_EMPTY","details":{"repo":"acme/website"}}}
```

## LOG_DESTINATION_FAILED

Status: 422 · Surface: api

When: a log destination did not accept the test line Whisk sends when an owner adds one, or
when someone asks for a test: it answered with a status outside 200 to 299, did not answer within
10 seconds, does not resolve, or resolves to an address that is not public. `details.status` is the
status it answered (0 when it did not answer) and `details.answer` the start of what it said. A
destination that did not answer reads "did not answer" whatever the reason, naming no address.
Nothing is saved when adding fails.

Fix: Check the URL (or the Datadog site), the headers and the key with the log service, then
add the destination again.

```json
{"error":{"code":"LOG_DESTINATION_FAILED","message":"logs.example.com answered 401 to a test line.","fix":"Check the URL, the headers and the key with your log service, then add the destination again.","docs":"https://skill.whisk.run/errors/LOG_DESTINATION_FAILED","details":{"status":401,"answer":"{\"error\":\"invalid token\"}"}}}
```

## STORAGE_QUOTA

Status: 402 · Surface: api

When: the org's storage is at its plan limit on a plan that does not bill storage past it (the
free app, a business with no card on file, or a paid plan during its free trial); new uploads are refused, reads continue.

Fix: Delete objects you no longer need, or ask an owner to upgrade.

```json
{"error":{"code":"STORAGE_QUOTA","message":"acme is using 1.0 GB of its 1.0 GB storage allowance.","fix":"Delete objects under the app's prefix you no longer need, or ask an owner to upgrade at https://whisk.run/o/acme/billing.","docs":"https://skill.whisk.run/errors/STORAGE_QUOTA","details":{"limit_bytes":1073741824,"used_bytes":1073741824}}}
```

## BUCKET_UNREACHABLE

Status: 502 · Surface: api, deploy, edge

When: a bucket the business brought did not answer the platform: the connection was refused,
reset or timed out, the name did not resolve, or it resolved to an address that is not on the
public internet. Every one of these reads the same, so the answer names no address and does not
say which happened. A deploy that writes static folders to the bucket stops with this code, and an
export that reads it names it as the cause. On the edge: a static file of an app whose business
brought its bucket could not be read from it (the bucket did not answer or refused), which the
control plane reads for the edge; the answer carries none of the bucket's own words or status.

Fix: Check that the endpoint is your provider's public https:// S3 address and that it is up,
then try again.

```json
{"error":{"code":"BUCKET_UNREACHABLE","message":"The bucket this business brought did not answer.","fix":"Check that the endpoint is your provider's public https:// S3 address and that it is up, then try again.","docs":"https://skill.whisk.run/errors/BUCKET_UNREACHABLE","details":{}}}
```

## FILES_NOT_KEPT

Status: 409 · Surface: api

When: whisk restore files was asked of an app whose business keeps its files in a bucket it
brought. Its deletes go straight to its own provider, so the platform kept no copy to put back.

Fix: Put the files back with the bucket's own versions or backups, at its provider.

```json
{"error":{"code":"FILES_NOT_KEPT","message":"This business keeps its files in a bucket of its own, whose deletes the platform never sees.","fix":"Put the files back with the bucket's own versions or backups, at its provider.","docs":"https://skill.whisk.run/errors/FILES_NOT_KEPT","details":{}}}
```

## UPLOAD_TOO_LARGE

Status: 413 · Surface: api

When: an upload form was asked for with a `max_bytes` above the 5 GB one object may be. A file
larger than the `max_bytes` a form was issued for is refused by the object store itself, which
answers `EntityTooLarge`.

Fix: Ask for a form with `max_bytes` at or under the limit in `details`, or split the file.

```json
{"error":{"code":"UPLOAD_TOO_LARGE","message":"An upload may be at most 5 GB; this form asked for 6.0 GB.","fix":"Ask for a form with max_bytes up to 5368709120, or split the file.","docs":"https://skill.whisk.run/errors/UPLOAD_TOO_LARGE","details":{"max_bytes":6442450944,"limit_bytes":5368709120}}}
```

## UPLOAD_NOT_RESUMABLE

Status: 410 · Surface: api, cli

When: an upload in parts was carried on or completed after the store dropped its parts (three
days after it started), or with an `upload_id` that is not the one its authorisation answered.

Fix: Upload the file again from the start; `whisk uploads add` does this by itself.

```json
{"error":{"code":"UPLOAD_NOT_RESUMABLE","message":"01JA-hero.mp4 can no longer be carried on: its parts were dropped or it was never started in parts.","fix":"Upload the file again from the start, such as with whisk uploads add.","docs":"https://skill.whisk.run/errors/UPLOAD_NOT_RESUMABLE","details":{"upload":"01JA"}}}
```

## FFMPEG_MISSING

Status: - · Surface: cli

When: `whisk uploads add --transcode-locally` was given a video or sound file and FFmpeg (`ffmpeg` and
`ffprobe`) is not on this computer's PATH.

Fix: Install FFmpeg, or leave out `--transcode-locally` for Whisk to transcode the file on its servers.

```json
{"error":{"code":"FFMPEG_MISSING","message":"ffmpeg is not installed on this computer, and --transcode-locally runs it here.","fix":"Install FFmpeg (https://ffmpeg.org/download.html, or brew install ffmpeg, or apt install ffmpeg), or leave out --transcode-locally for Whisk to transcode on its servers.","docs":"https://skill.whisk.run/errors/FFMPEG_MISSING"}}
```

## TRANSCODE_FAILED

Status: - · Surface: cli

When: `whisk uploads add --transcode-locally` ran FFmpeg on this computer and it could not read the file
or make one of its copies, such as with an FFmpeg built without libx264. Nothing was uploaded.

Fix: Install an FFmpeg built with libx264, or leave out `--transcode-locally` for Whisk to transcode the
file on its servers.

```json
{"error":{"code":"TRANSCODE_FAILED","message":"Cannot transcode walkthrough.mov here: FFmpeg could not make 720.mp4 (Unknown encoder 'libx264').","fix":"Install an FFmpeg built with libx264 (https://ffmpeg.org/download.html), or leave out --transcode-locally for Whisk to transcode it.","docs":"https://skill.whisk.run/errors/TRANSCODE_FAILED","details":{"file":"walkthrough.mov"}}}
```

## UPLOAD_PARTS_MISSING

Status: 409 · Surface: api

When: an upload in parts was completed before the store held every part at its size.

Fix: Send the parts in `details.missing`, asking `POST …/uploads/<id>/parts` for fresh URLs,
then complete it again.

```json
{"error":{"code":"UPLOAD_PARTS_MISSING","message":"01JA-hero.mp4 has 78 of its 80 parts; parts 41, 79 are not stored yet.","fix":"Send the missing parts, using POST …/uploads/<id>/parts for fresh URLs, then complete it again.","docs":"https://skill.whisk.run/errors/UPLOAD_PARTS_MISSING","details":{"upload":"01JA","missing":[41,79]}}}
```

## OBJECT_QUARANTINED

Status: 410 · Surface: api

When: the virus scan flagged an uploaded object; it was moved to `quarantine/` under the app's
prefix and a notification was sent.

Fix: Treat the upload as rejected in the app. An admin can inspect or delete it from the
dashboard.

```json
{"error":{"code":"OBJECT_QUARANTINED","message":"uploads/invoice-4412.pdf was quarantined: Eicar-Test-Signature.","fix":"Show the uploader that the file was rejected. An admin can review it at https://whisk.run/o/acme/apps/job-tracker/settings.","docs":"https://skill.whisk.run/errors/OBJECT_QUARANTINED","details":{"key":"uploads/invoice-4412.pdf","signature":"Eicar-Test-Signature","quarantine_key":"quarantine/uploads/invoice-4412.pdf"}}}
```


## FILE_NOT_READY

Status: 409 · Surface: edge

When: an uploaded file was asked for at `/.whisk/file/<id>` before its upload to the store
finished or its virus scan let it through. `details.status` is where the upload stands.

Fix: Ask again in a few seconds; the address is right.

```json
{"error":{"code":"FILE_NOT_READY","message":"spec-sheet.pdf has not finished uploading or its scan.","fix":"Ask again in a few seconds; the address is right.","docs":"https://skill.whisk.run/errors/FILE_NOT_READY","details":{"id":"01J9ABC","status":"authorised"}}}
```

## MEDIA_NOT_READY

Status: 409 · Surface: api, edge

When: a converted copy of an uploaded video or audio file was asked for at
`/.whisk/media/<id>/<file>` before the conversion made it, or the conversion failed or is held
until the month's conversion allowance renews. The original plays meanwhile at
`/.whisk/media/<id>/original`.

Fix: Read `/.whisk/media/<id>` for the status and the sources that exist, or use the player
(`/.whisk/player.js`), which plays the original until the copies are ready.

```json
{"error":{"code":"MEDIA_NOT_READY","message":"site-walkthrough.mov is still being converted; 720.mp4 is not ready.","fix":"Read /.whisk/media/01J9ABC for what exists, or play /.whisk/media/01J9ABC/original until it is ready.","docs":"https://skill.whisk.run/errors/MEDIA_NOT_READY","details":{"id":"01J9ABC","status":"converting","file":"720.mp4"}}}
```
## IMAGE_NOT_READY

Status: 409 · Surface: edge

When: an uploaded image was asked for at `/.whisk/img/<id>` before its file reached the store:
the upload's form was issued but the browser's POST has not finished. The answer carries
`Retry-After: 5` and is never cached.

Fix: Ask again once the upload has finished; the address is right and stays right.

```json
{"error":{"code":"IMAGE_NOT_READY","message":"team-photo.jpg has not finished uploading.","fix":"Ask again once the upload's POST to the store has finished; the address is right.","docs":"https://skill.whisk.run/errors/IMAGE_NOT_READY","details":{"id":"01J9ABC"}}}
```

## IMAGE_UNREADABLE

Status: 422 · Surface: edge

When: an upload authorised as an image could not be read as one by the resizer: the file is
damaged, is in a format imgproxy does not read, or is larger than 50 megapixels. It is
recorded on the upload, so later requests answer at once, and `GET …/uploads/<id>` shows it as
`image.detail`.

Fix: Show the uploader that the picture could not be used and ask for it again as a JPEG, PNG,
WebP, AVIF, GIF or HEIC file under 50 megapixels.

```json
{"error":{"code":"IMAGE_UNREADABLE","message":"scan.tiff: The file could not be read as an image, or is larger than 50 megapixels.","fix":"Upload the picture again as a JPEG, PNG, WebP, AVIF, GIF or HEIC file under 50 megapixels.","docs":"https://skill.whisk.run/errors/IMAGE_UNREADABLE","details":{"id":"01J9ABC","content_type":"image/tiff"}}}
```

## NOT_AN_IMAGE

Status: 415 · Surface: edge

When: `/.whisk/img/<id>` names an upload whose `content_type` is not `image/*`, such as a PDF
or a video.

Fix: Resize only uploads authorised with an image content type. Play video and audio at
`/.whisk/media/<id>`, and give other files out with `GET …/uploads/<id>`.

```json
{"error":{"code":"NOT_AN_IMAGE","message":"invoice-4412.pdf is application/pdf, not an image.","fix":"Use /.whisk/img/ for uploads authorised with an image/* content_type; play video and audio at /.whisk/media/<id>.","docs":"https://skill.whisk.run/errors/NOT_AN_IMAGE","details":{"id":"01J9ABC","content_type":"application/pdf"}}}
```

## MEDIA_LINK_EXPIRED

Status: 403 · Surface: edge

When: a signed link to an image or video (`/.whisk/img/<id>` or `/.whisk/media/<id>` with
`exp`, `kid` and `sig`, from `POST …/uploads/links`) is used after its `exp`. The signature is
checked first, so only a genuine link is told it expired. The answer is never cached.

Fix: Draw the page again so the app issues a fresh link. Issue links when the page is drawn,
for as long as the page needs them (an hour unless `expires_in` says otherwise, twelve hours at
most), rather than storing them.

```json
{"error":{"code":"MEDIA_LINK_EXPIRED","message":"This link expired at 2026-10-09T05:00:00Z.","fix":"Draw the page again: the app issues a fresh link with POST …/uploads/links each time it shows the file.","docs":"https://skill.whisk.run/errors/MEDIA_LINK_EXPIRED","details":{"expired_at":"2026-10-09T05:00:00Z"}}}
```

## MEDIA_LINK_INVALID

Status: 403 · Surface: edge

When: a request to `/.whisk/img/<id>` or `/.whisk/media/<id>` carries a `sig` that does not
verify: its query was changed (another size, a later `exp`), it was made for another upload or
another app, its `exp`, `kid` or `sig` is malformed, or it was signed with a key the app has
since rotated. A request with a `sig` is judged by it alone, so a wrong one is refused even for
someone signed in. The answer is never cached.

Fix: Use the link exactly as `POST …/uploads/links` answered it. For another size, ask for
another link; after a rotation, issue new links.

```json
{"error":{"code":"MEDIA_LINK_INVALID","message":"The link's signature does not match what it asks for: it was changed, or it was made for another size, file or app.","fix":"Use the link exactly as POST …/uploads/links answered it, changing nothing in its query; ask for another size with a new link.","docs":"https://skill.whisk.run/errors/MEDIA_LINK_INVALID"}}
```
## EXPORT_IN_PROGRESS

Status: 409 · Surface: api, cli

When: an export job is already running for the org.

Fix: Wait for it; `whisk export --wait` follows the existing job.

```json
{"error":{"code":"EXPORT_IN_PROGRESS","message":"An export started at 2026-09-07T10:02:00Z is still running.","fix":"Run whisk export --wait to follow it; a new export can start when it finishes.","docs":"https://skill.whisk.run/errors/EXPORT_IN_PROGRESS","details":{"job_id":"01J9","started_at":"2026-09-07T10:02:00Z"}}}
```

## EXPORT_FAILED

Status: - · Surface: api (the export's record), cli

When: an export could not be written: a piece of it could not be read, or the org's bucket
refused the archive. `details.piece` names where it stopped, and `details.cause_code` the code of
the part that failed when there is one.

Fix: Start the export again. If it stops at the same piece, report it with `whisk feedback
--kind bug --code EXPORT_FAILED`, naming the export's id and `details.piece`.

```json
{"error":{"code":"EXPORT_FAILED","message":"The export stopped at apps/notes/databases/production.dump.","fix":"Start the export again. If it stops at the same piece, report it with whisk feedback --kind bug --code EXPORT_FAILED --message \"export <id> stopped at <piece>\".","docs":"https://skill.whisk.run/errors/EXPORT_FAILED","details":{"piece":"apps/notes/databases/production.dump","cause_code":"DATABASE_FAILED"}}}
```

## RESTORE_NOT_AVAILABLE

Status: 402 · Surface: api, cli

When: self-service point-in-time restore was requested on a plan without it, or for a time
outside the retention window.

Fix: Choose a time within the last 30 days, or ask an owner to upgrade. The platform's own
backups still cover the org.

```json
{"error":{"code":"RESTORE_NOT_AVAILABLE","message":"Self-service restore is not included in the Starter plan.","fix":"Ask an owner to upgrade at https://whisk.run/o/acme/billing, or contact support@whisk.run for a restore done by Whisk.","docs":"https://skill.whisk.run/errors/RESTORE_NOT_AVAILABLE","details":{"plan":"starter","retention_days":30}}}
```

## RESTORE_IN_PROGRESS

Status: 409 · Surface: api, cli

When: a self-service restore, or a rollback with its data (`whisk rollback --data`), was
requested for an app that already has a restore queued or running, a rollback with its data that
has not finished, or an update that holds the app's requests while it switches. Each can put a
copy in the live database's place, and two at once race for its name, so one runs at a time.
`details.restore` names the restore, or `details.deploy` the rollback's or the update's deploy.

Fix: Wait for it to finish: `whisk restore show <id> --wait` follows a restore
(`GET /orgs/:org/apps/:app/restores/:id`), `whisk deploys info <deploy>` shows where a rollback
or an update stands, and `whisk restore list` lists the app's restores.

```json
{"error":{"code":"RESTORE_IN_PROGRESS","message":"A restore started at 2026-09-16T10:02:00Z is still running.","fix":"Wait for it to finish: whisk restore show 01J9 --wait follows it (GET /orgs/:org/apps/:app/restores/01J9).","docs":"https://skill.whisk.run/errors/RESTORE_IN_PROGRESS","details":{"restore":"01J9","started_at":"2026-09-16T10:02:00Z"}}}
```

## RESTORE_NOT_FINISHED

Status: 409 · Surface: api, cli

When: `whisk restore discard` named a restore that is still queued or running, so the copy it
makes beside the live database is not finished. `details.restore` names it.

Fix: Wait for it to end with `whisk restore show <id> --wait`, then discard it.

```json
{"error":{"code":"RESTORE_NOT_FINISHED","message":"Restore 01J9 is still running, so its copy is not finished.","fix":"Wait for it to end with whisk restore show 01J9 --wait, then discard it.","docs":"https://skill.whisk.run/errors/RESTORE_NOT_FINISHED","details":{"restore":"01J9","status":"running"}}}
```

## RESTORE_NO_COPY

Status: 409 · Surface: api, cli

When: `whisk restore discard` named a restore that has no copy beside the live database to drop:
it swapped its copy in, so that copy is the live database, or it made none. Nothing was dropped.
A discard only ever drops a copy a restore made, never the live database.

Fix: Nothing to discard. `whisk restore list` shows the app's restores and the copies they made;
a database a swap set aside is dropped on its own after 7 days.

```json
{"error":{"code":"RESTORE_NO_COPY","message":"Restore 01J9 swapped its copy in, so that copy is the app's live database now.","fix":"Nothing to discard: the database it set aside, app_01j9_pre_1795473920, is dropped on its own after 7 days. whisk restore show 01J9 says when it finished.","docs":"https://skill.whisk.run/errors/RESTORE_NO_COPY","details":{"restore":"01J9","previous":"app_01j9_pre_1795473920"}}}
```

## APP_NOT_RESTORABLE

Status: 409 · Surface: api, cli

When: `whisk apps restore <id>` named an app that is not deleted, or whose 7 days are up and
whose data was released. An app whose slug another app of the business now uses is restored, not
refused: it comes back stopped as `deleted-<its id>`, and `whisk apps rename` gives it a name.

Fix: `whisk apps deleted` lists the apps that can still be restored. A released app cannot be
brought back from here; if it was deleted by mistake within the last 30 days, ask with `whisk
feedback`.

```json
{"error":{"code":"APP_NOT_RESTORABLE","message":"crm is not a deleted app that can still be restored: an app is restorable for 7 days after it is deleted, until its data is released.","fix":"Nothing can bring it back from here. If it was deleted by mistake less than 30 days ago, ask Whisk's support with whisk feedback.","docs":"https://skill.whisk.run/errors/APP_NOT_RESTORABLE","details":{"app":"01J9","status":"deleted"}}}
```

## RESOURCE_TAKEN

Status: 409 · Surface: api

When: a provider answered with a thing the platform's record already holds for another business:
the same id at the same provider and account (a bucket, a sending domain, a GitHub installation).
The platform never records one thing as two businesses', because releasing it for one would
delete it for the other.

Fix: Use another one, or ask its business to remove it first.

```json
{"error":{"code":"RESOURCE_TAKEN","message":"That github installation (51234) already belongs to another business on Whisk.","fix":"Use another one, or ask its business to remove it first.","docs":"https://skill.whisk.run/errors/RESOURCE_TAKEN","details":{"kind":"github_installation","id":"51234"}}}
```

## EMAIL_DOMAIN_TAKEN

Status: 409 · Surface: api, cli

When: a business adds a sending domain another business on Whisk already sends from, or one of
Whisk's own domains or a name under one. A sending domain belongs to one business, so removing it
from one never stops another's mail or Whisk's. Within a business, an app registering a domain
the whole business already has (`details.held_by` is `business`: every app sends from it
already) or another of its apps registered (`held_by` is `app`, `details.app` names it), and a
business adding in Settings a domain one of its apps registered, are refused the same way.

Fix: Send from a domain only your business uses, such as a subdomain like
mail.yourbusiness.com. If the domain is yours, remove it from the other business first. An app
sends from a domain of the whole business without registering it.

```json
{"error":{"code":"EMAIL_DOMAIN_TAKEN","message":"mail.acme.com is already a sending domain of another business on Whisk.","fix":"Send from a domain only your business uses, such as a subdomain like mail.yourbusiness.com. If the domain is yours, remove it from the other business first.","docs":"https://skill.whisk.run/errors/EMAIL_DOMAIN_TAKEN","details":{"domain":"mail.acme.com"}}}
```

## RESTORE_POINT_NOT_ARCHIVED

Status: 503 · Surface: api, cli

When: `whisk db snapshot`, or `whisk db query --confirm` on production, took a restore point
that did not reach the backup archive within 90 seconds, so a restore could not reach it.
Nothing was changed: the confirmed SQL did not run. A deploy whose migration meets the same
fails with `MIGRATE_FAILED` (`details.step` `snapshot`) before the migration runs.

Fix: Wait a few minutes and run the command again (a confirmed query needs a fresh preview and
code). This is on Whisk's side; if it repeats, send it with `whisk feedback`.

```json
{"error":{"code":"RESTORE_POINT_NOT_ARCHIVED","message":"The restore point did not reach the backup archive, so it could not be restored to. Nothing was changed.","fix":"Wait a few minutes and run the command again; a confirmed query needs a fresh preview and code. If it repeats, send it with whisk feedback.","docs":"https://skill.whisk.run/errors/RESTORE_POINT_NOT_ARCHIVED","details":{"restore_point":"snapshot-01J9-20261006T101500Z","lsn":"0/3000060"}}}
```

## DB_ACCESS_OFF

Status: 403 · Surface: api, cli

When: `whisk db query`, `whisk db schema`, `whisk db shell` or `whisk db url` was used in an org
whose owners turned database access from outside the app off (`settings.db_access = false`).

Fix: Run the query from inside the app, or ask an owner or admin to turn database access on
under the org's settings.

```json
{"error":{"code":"DB_ACCESS_OFF","message":"Database access from laptops is turned off for acme.","fix":"An owner or admin can turn it on under settings, or run the query from inside the app.","docs":"https://skill.whisk.run/errors/DB_ACCESS_OFF","details":{"setting":"db_access"}}}
```

## CONFIRM_REQUIRED

Status: 409 · Surface: api, cli

When: `whisk db query` was given SQL that would change or remove existing data: update or
delete rows (upserts and cascades included), drop, alter, truncate or revoke something, or
`create or replace` a definition. The platform ran it in a transaction, recorded its effect and
rolled it back, so nothing was changed. `details` carries the `effect` (per statement, and
rows inserted, updated and deleted per table), the `code` and when it expires.

Fix: Check the effect is what you meant, then run `whisk db query --confirm <code>` within ten
minutes. A restore point is taken first, and the SQL commits only if it does the same again.
Whether that restore point can be returned to depends on the plan: the fix says so, and
`details.restorable` is `true` where `whisk restore` reaches it (within the plan's restore window,
7 days on Starter and Team and 30 on Business) and `false` on Free, where nothing undoes
the change and the rows it touches should be copied first with `whisk db query "select ..." --json`.

```json
{"error":{"code":"CONFIRM_REQUIRED","message":"Nothing was changed yet. This would delete 48 rows in public.orders in the production database.","fix":"Check that this is what you meant, then run whisk db query --confirm wq_mfrgg4dfmzxw2 before 2026-09-29T12:10:00Z to do it; a restore point is taken first, and whisk restore --at <its time> returns to it for the next 7 days.","docs":"https://skill.whisk.run/errors/CONFIRM_REQUIRED","details":{"code":"wq_mfrgg4dfmzxw2","expires_at":"2026-09-29T12:10:00Z","environment":"production","database":"app_a1","restorable":true,"effect":{"statements":[{"command":"DELETE 48","rows":48}],"tables":[{"table":"public.orders","inserted":0,"updated":0,"deleted":48}]}}}}
```

## CALL_FAILED

Status: - · Surface: cli

When: `whisk call` reached the app and the app answered outside 2xx (a 4xx for a request it
refused, a 5xx for its own failure) or with a redirect, which `whisk call` does not follow. The
edge's own refusals keep their codes (`AGENT_CATEGORY`, `TOKEN_SCOPE`, `FORBIDDEN_ROLE`).
`details` carries the `status`, `method`, `url`, the app's `body` (JSON when it answered JSON),
its `request_id` and, for a redirect, `location`.

Fix: Read the app's answer in `details.body`, correct the request and send it again. `whisk logs
--since 10m` shows the app's side of it. For a redirect, send the request to the path in
`details.location` if it is the app's own.

```json
{"error":{"code":"CALL_FAILED","message":"The app answered PATCH /cms/api/product-pages/4 with 400 Bad Request.","fix":"Read the app's answer in details.body, correct the request and send it again. whisk logs --since 10m shows the app's side of it.","docs":"https://skill.whisk.run/errors/CALL_FAILED","details":{"status":400,"method":"PATCH","url":"https://site--acme.whisk.page/cms/api/product-pages/4","body":{"errors":[{"message":"The following field is invalid: title"}]},"request_id":"01JB8Z0K3V6Q2N7X4M5R9T1W2Y"}}}
```

## CONFIRM_INVALID

Status: 409 · Surface: api, cli

When: `whisk db query --confirm` named a code that does not exist, was already used, is more
than ten minutes old, or was issued to someone else.

Fix: Run the SQL again without `--confirm` for a fresh preview and code.

```json
{"error":{"code":"CONFIRM_INVALID","message":"That code is unknown, used, expired or someone else's.","fix":"Run the SQL again without --confirm for a fresh preview and code.","docs":"https://skill.whisk.run/errors/CONFIRM_INVALID","details":{}}}
```

## CONFIRM_CHANGED

Status: 409 · Surface: api, cli

When: a confirmed `whisk db query` would now do something other than its preview said, because
the data changed in between. It was rolled back; nothing was changed. The code is used up.

Fix: Run the SQL again without `--confirm` for a fresh preview and code.

```json
{"error":{"code":"CONFIRM_CHANGED","message":"Nothing was changed: the SQL would now delete 50 rows in public.orders, not delete 48 rows in public.orders as the preview said.","fix":"Run the SQL again without --confirm for a fresh preview and code.","docs":"https://skill.whisk.run/errors/CONFIRM_CHANGED","details":{}}}
```

## QUERY_SLOW

Status: - · Surface: container (a warning in the app's logs)

When: a query of the app's production database ran longer than the platform's slow-query line
(one second). The query ran to the end; nothing is stopped or limited. The line names the
statement with its values taken out, how often it ran slow in the last ten minutes and the
slowest time, and says each statement at most once a day.

Fix: Add an index on the columns the query's WHERE, JOIN and ORDER BY read (EXPLAIN shows a Seq
Scan on a large table when one is missing), or fetch fewer rows at once.

```json
{"error":{"code":"QUERY_SLOW","message":"A query ran for 2.5 s (3 times in the last 10 minutes): SELECT * FROM orders WHERE email = ?. It ran to the end.","fix":"Add an index on the columns its WHERE, JOIN and ORDER BY read, or fetch fewer rows at once.","docs":"https://skill.whisk.run/errors/QUERY_SLOW"}}
```

## QUERY_FAILED

Status: 422 · Surface: api, cli

When: PostgreSQL refused the SQL `whisk db query` sent: a syntax error, a missing table, a
constraint, a statement past the 30-second limit (`57014`), a lock held for more than five
seconds (`55P03`), or a statement that cannot run inside a transaction. `details.sqlstate` is
PostgreSQL's own code. The transaction was rolled back; nothing was changed.

Fix: Read PostgreSQL's message, fix the SQL and run it again.

```json
{"error":{"code":"QUERY_FAILED","message":"PostgreSQL refused the SQL: relation \"ordrs\" does not exist.","fix":"Fix the SQL and run it again. Nothing was changed.","docs":"https://skill.whisk.run/errors/QUERY_FAILED","details":{"sqlstate":"42P01","position":15}}}
```

## QUERY_RESULT_TOO_LARGE

Status: 422 · Surface: api, cli

When: `whisk db query` was stopped because the database sent more than the control plane reads
for one call: a single row, error or notice larger than 8 MiB (`details.kind` is `message`), or
more than 256 MiB of rows across the SQL's results (`details.kind` is `rows`), counting rows
past `limit` that are counted but not answered. The connection was dropped, which rolls the
transaction back; nothing was changed.

Fix: Narrow what the SQL returns: a `where` clause or a `limit`, `count(*)` to count, and
`left(col, 1000)` or `length(col)` for a very large value.

```json
{"error":{"code":"QUERY_RESULT_TOO_LARGE","message":"The database sent a single row or message larger than 8 MiB, so the query was stopped. Nothing was changed.","fix":"Select fewer or shorter columns, for example left(body, 1000) or length(body) instead of body, and run it again.","docs":"https://skill.whisk.run/errors/QUERY_RESULT_TOO_LARGE","details":{"limit_bytes":8388608,"kind":"message"}}}
```

## QUERY_BUSY

Status: 429 · Surface: api, cli

When: `whisk db query` or `whisk db schema` waited five seconds for a place and did not start:
the org already had two of them running, or the platform sixteen. Nothing ran.

Fix: Wait for the running queries to finish and send it again (`details.retry_after` seconds);
run queries one after another rather than at once.

```json
{"error":{"code":"QUERY_BUSY","message":"The org already has 2 database queries running, or the platform has 16; this one waited 5s and did not start.","fix":"Wait for the running queries to finish, then send it again; run queries one after another rather than at once.","docs":"https://skill.whisk.run/errors/QUERY_BUSY","details":{"per_org":2,"at_once":16,"retry_after":5}}}
```

## DB_URL_PRIVATE

Status: - · Surface: cli

When: `whisk db url` or `whisk db connect` was run where the platform runs no public database
proxy, so the connection string's address is inside the app's network and does not answer from
outside.

Fix: Use `whisk db query "<sql>"` or `whisk db schema`, which run on the platform. `--private`
prints the inside address anyway, for use from inside the platform.

```json
{"error":{"code":"DB_URL_PRIVATE","message":"The production database's address is inside the platform, so it does not answer from this machine.","fix":"Use whisk db query \"<sql>\" for rows as JSON or whisk db schema for the tables; both run on the platform.","docs":"https://skill.whisk.run/errors/DB_URL_PRIVATE","details":{"environment":"production"}}}
```

## PLATFORM_UNAVAILABLE

Status: 503 · Surface: api, edge, cli

When: a platform component is down. The response is temporary and safe to retry. The CLI
answers with it when it could not reach the platform, when a download or stream was cut off,
or when a successful answer was not the API's JSON (a proxy or captive portal answered
instead); it has already retried a call that was safe to and exits 5.

Fix: Retry with backoff. Status is at `https://whisk.run/status`.

```json
{"error":{"code":"PLATFORM_UNAVAILABLE","message":"The platform is temporarily unavailable.","fix":"Retry with backoff. See https://whisk.run/status for the current status.","docs":"https://skill.whisk.run/errors/PLATFORM_UNAVAILABLE","details":{"retry_after":10}}}
```

## ANALYTICS_VERSION_SKEW

Status: 502 · Surface: api, dashboard

When: analytics answered a reading but refused the question itself, as it does for a moment while
the platform's parts are on different versions during an update. Visits are still being counted;
only this reading could not be made.

Fix: Retry in a few minutes. If it persists, report it with
`whisk feedback --kind bug --code ANALYTICS_VERSION_SKEW`: it is the platform's to fix, and nothing
in the app changes it.

```json
{"error":{"code":"ANALYTICS_VERSION_SKEW","message":"Analytics refused this reading (400) while the platform is between versions.","fix":"Retry in a few minutes; if it persists, report it with whisk feedback --kind bug --code ANALYTICS_VERSION_SKEW.","docs":"https://skill.whisk.run/errors/ANALYTICS_VERSION_SKEW","details":{"status":400}}}
```

## NODE_DOWN

Status: 503 · Surface: api, edge, cli

When: the server hosting the app is not answering. From `whisk db query` and `whisk db schema` it
means the environment's database did not answer the connection at all; a database that answers
and refuses the password is `DATABASE_CREDENTIALS_REJECTED` instead.

Fix: Wait. Nothing the app can do; deploys are refused until the app is running again.

```json
{"error":{"code":"NODE_DOWN","message":"This could not be done just now.","fix":"Retry in a few minutes. See https://whisk.run/status.","docs":"https://skill.whisk.run/errors/NODE_DOWN","details":{}}}
```

## PACKAGE_CHECK_OFF

Status: 409 · Surface: api

When: lockfiles are sent to be checked before a deploy (`whisk doctor`) on a platform that sends
no lockfile to osv.dev, because the platform's team turned it off. Nothing was checked or sent.

Fix: Deploy as usual: once the app is live the platform's registry checks the packages in its
image.

```json
{"error":{"code":"PACKAGE_CHECK_OFF","message":"This platform does not send lockfiles to osv.dev, so they cannot be checked before a deploy.","fix":"Deploy as usual: once the app is live the platform's registry checks the packages in its image. The platform's team can turn the lockfile check on with WHISK_OSV=on.","docs":"https://skill.whisk.run/errors/PACKAGE_CHECK_OFF","details":{"setting":"WHISK_OSV"}}}
```

## MIGRATION_RISKY

Status: - · Surface: git (a warning)

When: a push to the production branch adds a migration that removes or renames a table, column,
view, function or type, or changes a column's type. The push is accepted and the deploy runs as
before, with a restore point taken before the migration. The version live while the migration
runs may still read what it removes, and a type change writes the table again, holding its reads
and writes until it ends.

Fix: Deploy code that no longer uses the name first, then the migration in a later deploy; for a
type change on a large table, add a new column, fill it in batches and switch reads to it.
`whisk rollback --data` puts the data back.

```json
{"error":{"code":"MIGRATION_RISKY","message":"db/migrations/0012_drop.sql:1 removes companies.phone while the version live now may still read it, so its requests can fail until this deploy takes over.","fix":"Deploy code that no longer uses companies.phone first, then the migration in a later deploy. The deploy takes a restore point before the migration, and whisk rollback --data puts the data back.","docs":"https://skill.whisk.run/errors/MIGRATION_RISKY"}}
```

## REPO_LARGE

Status: - · Surface: git (a warning), cli

When: the history a push leaves is over 500 MB. The push is accepted: a repository counts towards
the business's storage allowance like its files and databases, and no plan limits its size. Every
build clones it, so a large one slows each deploy. `whisk doctor` reports the same as W070.

Fix: Move media, downloads and other large files into the app's storage, then squash or clean up
the history that holds them (`git filter-repo`) and force push.

```json
{"error":{"code":"REPO_LARGE","message":"The repository is 640 MB. It counts towards the storage allowance, and every build clones it, which slows each deploy.","fix":"Move media, downloads and other large files into the app's storage, then squash or clean up the history that holds them (git filter-repo) and force push.","docs":"https://skill.whisk.run/errors/REPO_LARGE"}}
```

## SOURCE_CHANGED

Status: 409 · Surface: api

When: files were sent to deploy (`POST /apps/:app/source`, the assistant connector's
`deploy_app`) with a `base_commit` that is no longer the tip of the app's default branch, or
another push landed while this one was being made. Someone else changed the app since its files
were read.

Fix: Read the app's files again (`read_app_files`), apply the change to what is there now, and
send it with the new commit as `base_commit`.

```json
{"error":{"code":"SOURCE_CHANGED","message":"The app changed since its files were read: the default branch is now at 3f9c2a1b7d0e.","fix":"Read the app's files again, apply your change to them, and deploy with base_commit 3f9c2a1b7d0e.","docs":"https://skill.whisk.run/errors/SOURCE_CHANGED","details":{"commit":"3f9c2a1b7d0e4c55a1b2c3d4e5f60718293a4b5c","base_commit":"9a8b7c6d5e4f3a2b1c0d9e8f7a6b5c4d3e2f1a0b"}}}
```

## PUSH_BEHIND

Status: - · Surface: cli

When: `whisk deploy` pushed a branch that someone else has pushed to since this copy last
pulled, and it could not bring this copy up to date by itself. `whisk deploy` fetches the
branch and rebases this copy's commits onto it when they rebase cleanly, so this answer means one
of: the rebase conflicts (`details.conflicts` lists the files, and nothing in the copy changed),
this copy's commits are already on another remote and rebasing them would fork that history
(`shared`), the deployed branch is not the one checked out (`not_checked_out`), the branch moved
again during the catch-up (`raced`), the rebase stopped for another reason (`rebase_failed`), or
the fetch failed (`fetch_failed`). `details.reason` says which; `details.remote_commit` is the
branch's commit on Whisk, `details.behind` the commits this copy lacks, `details.ahead` this
copy's own.

Fix: Bring the other person's commits into this copy (`git rebase whisk/<branch>`, or `git merge
whisk/<branch>` when the commits are shared), resolve any conflicts so both changes still do what
they were meant to, run the tests, and run `whisk deploy` again. Never force-push: it deletes the
other person's work.

```json
{"error":{"code":"PUSH_BEHIND","message":"Someone else pushed to main on Whisk since this copy last pulled: it is at 3f9c2a1b7d0e, with 2 commit(s) this copy does not have. Rebasing this copy's 1 commit(s) onto them conflicts in src/jobs.ts, so nothing here was changed.","fix":"Run git rebase whisk/main, resolve the conflicts in src/jobs.ts so both changes still do what they were meant to, git add them and run git rebase --continue, run the tests, then run whisk deploy again. Never force-push: it deletes the other person's work.","docs":"https://skill.whisk.run/errors/PUSH_BEHIND","details":{"branch":"main","reason":"conflict","remote_commit":"3f9c2a1b7d0e4c55a1b2c3d4e5f60718293a4b5c","behind":2,"ahead":1,"conflicts":["src/jobs.ts"]}}}
```

## INVALID_REQUEST

Status: 400 · Surface: api, hooks

When: the request body or parameters do not match what the endpoint expects: malformed JSON, a
missing field, a wrong type.

Fix: Fix the request as described in `details.problems`.

```json
{"error":{"code":"INVALID_REQUEST","message":"The event is missing name.","fix":"Send {\"name\": \"<event name>\", \"data\": {...}} with an optional dedupe_key.","docs":"https://skill.whisk.run/errors/INVALID_REQUEST","details":{"problems":[{"path":"/name","message":"required"}]}}}
```

## CONFLICT

Status: 409 · Surface: api

When: another request created or changed the same thing at the same moment, so this one could not
be applied as sent. Limiting a sending domain to one app answers it while other apps still send
from the domain (`details.senders` names them).

Fix: Read the current state and retry the request if it still applies.

```json
{"error":{"code":"CONFLICT","message":"Another request changed this at the same moment.","fix":"Read the current state and retry the request if it still applies.","docs":"https://skill.whisk.run/errors/CONFLICT"}}
```

## STATE_CHANGED

Status: 409 · Surface: api

When: the request would move something along a way it cannot go from where it now stands, most
often because another request or the platform's own work moved it at the same moment (a restore
that ended while it was being changed). Every record with a status moves only by the moves its
state machine names, and the platform refuses any other. `details.machine`, `details.from` and
`details.to` name the move.

Fix: Read the current state and retry the request if it still applies.

```json
{"error":{"code":"STATE_CHANGED","message":"This moved on at the same moment, so it cannot go from failed to done.","fix":"Read the current state and retry the request if it still applies.","docs":"https://skill.whisk.run/errors/STATE_CHANGED","details":{"machine":"restores","from":"failed","to":"done"}}}
```

## NOT_FOUND

Status: 404 · Surface: api, edge

When: the org, app, deploy, run, secret or other resource in the URL does not exist or is not
visible to this token. On the edge: the hostname belongs to no app (a removed preview, a deleted
app, a typo under the apps domain); every name under a wildcard certificate reaches the edge, so
the edge answers this rather than an empty response. `details.kind` is `hostname`. Also on the
edge: a path only an attacker's scanner asks for (WordPress, PHP, secrets or version control files such as
`/.env` and `.git`); `details.kind` is `path`. An app whose live deploy holds files at WordPress or
PHP paths (`wp-content/`, a `.php` file) is passed those addresses; secrets and version control
files are never served. Also on the edge: a static file
of an app whose business brought its bucket that the bucket does not have, or a request for one
that is not a GET or HEAD. Also from `db query`: the copy `--database` names is no longer there,
since a copy from a restore or from an update's rehearsal is kept only for a while;
`details.kind` is `database`.

Fix: Check the identifiers with the matching `list` command; `whisk use <org>/<app>` fixes a
directory bound to the wrong app. For a copy no longer there, leave `--database` out to read the
live data.

```json
{"error":{"code":"NOT_FOUND","message":"No app named job-trakcer in org acme.","fix":"Run whisk apps list to see the app slugs, then whisk use acme/<slug>.","docs":"https://skill.whisk.run/errors/NOT_FOUND","details":{"kind":"app","org":"acme","slug":"job-trakcer"}}}
```

## NEEDS_HUMAN

Status: - · Surface: cli

When: a CLI command reached a point only a human can complete: login approval, setting a secret
value, connecting an account, confirming the org, or approving an invite, a removal or a change to
who can open an app that the agent asked for (`details.request_id`). The
CLI prints the URL and exits 2. After a
deploy, a `NEEDS_HUMAN` block lists unset secrets even though the deploy succeeded.

Fix: Show the human the URL and the names exactly as printed, then wait or continue with work
that does not depend on it.

```json
{"error":{"code":"NEEDS_HUMAN","message":"2 secrets need a value before the app can use them: XERO_CLIENT_SECRET, SLACK_WEBHOOK_URL.","fix":"Ask an owner, admin or developer to set them at https://whisk.run/o/acme/secrets. The app restarts automatically when they are set.","docs":"https://skill.whisk.run/errors/NEEDS_HUMAN","details":{"url":"https://whisk.run/o/acme/secrets","names":["XERO_CLIENT_SECRET","SLACK_WEBHOOK_URL"]}}}
```

## ACCESS_WOULD_BE_EMPTY

Status: 409 · Surface: api, cli

When: a change to who can open an app would leave nobody able to open it: `whisk access set`
or `whisk access revoke` with nobody left, or a PUT of `/v1/orgs/{org}/apps/{app}/access` that
grants nobody. Whisk refuses it when the change is asked for and again when a person approves
it, worked out from who can open the app at that moment. `details.app` names the app.

Fix: Say who should open the app instead, in one change: `whisk access set --only me` (or an
email or a group) makes them the only ones. To take the app away from everyone, delete it.

```json
{"error":{"code":"ACCESS_WOULD_BE_EMPTY","message":"This change would leave nobody able to open crm.","fix":"Say who should open it instead, such as whisk access set --only me, or delete the app with whisk apps delete.","docs":"https://skill.whisk.run/errors/ACCESS_WOULD_BE_EMPTY","details":{"app":"crm"}}}
```

## REQUEST_CLOSED

Status: 409 · Surface: api, cli

When: a change an agent asked a person to approve, or a person asked the owners to approve, is no longer waiting: it was already approved or declined, or its
time ran out (24 hours for a person, 7 days for the owners). The API answers it to a second
approve or decline; `whisk requests show` answers it for a declined or expired request.
`details.status` says which.

Fix: Nothing changed for an expired or declined request. If the change is still wanted, run the
command again for a new request and show the person its link.

```json
{"error":{"code":"REQUEST_CLOSED","message":"This request was declined, so nothing changed.","fix":"If the change is still wanted, run the command again for a new request and show the person its link.","docs":"https://skill.whisk.run/errors/REQUEST_CLOSED","details":{"request_id":"01J9ZQ3M4K8V7T2N5R6S0XWYAB","status":"declined"}}}
```

## UPDATE_FAILED

Status: - · Surface: cli

When: `whisk update` could not install the release the platform serves: the download does not
match `SHA256SUMS`, `SHA256SUMS.sig` does not verify under the release key the build embeds,
the release has no binary for this platform, or the running binary could not be replaced.
`details.asset` names the file; `details.path` the binary.

Fix: Run `whisk update` again. If the checksum or signature fails the same way, do not install
it (the binary you have keeps working) and report it with `whisk feedback --kind bug --code
UPDATE_FAILED`; if the binary cannot be replaced, make its directory writable or reinstall with
the install script.

```json
{"error":{"code":"UPDATE_FAILED","message":"The downloaded whisk_linux_amd64 does not match SHA256SUMS.","fix":"Run whisk update again; if it fails the same way the release on the platform is inconsistent: do not install it, and report it with whisk feedback --kind bug --code UPDATE_FAILED.","docs":"https://skill.whisk.run/errors/UPDATE_FAILED","details":{"asset":"whisk_linux_amd64","want":"9f3c…","got":"1a2b…"}}}
```

## TEMPLATE_UNAVAILABLE

Status: - · Surface: cli

When: `whisk init --template shop` or `--template site` could not download the template. The shop
and the website are not carried in the CLI: each is its own public repository
(`github.com/whiskcloud/shop`, `github.com/whiskcloud/site`), and the CLI downloads the
copy released with it, or `main` for a build that is not a release. The download failed, answered
something other than 200, or was not a template (a gzip archive of plain files with a
`whisk.yaml`). `details.url` names the address. Nothing was written.

Fix: Check the connection and run the same `whisk init` again. `WHISK_TEMPLATES_URL` (an https
address) overrides where the template repositories are.

```json
{"error":{"code":"TEMPLATE_UNAVAILABLE","message":"The shop template could not be downloaded from https://github.com/whiskcloud/shop/archive/refs/tags/2026.10.10-d6839a41.tar.gz: it answered HTTP 404.","fix":"Check the connection and run whisk init --template shop again. WHISK_TEMPLATES_URL overrides where templates come from.","docs":"https://skill.whisk.run/errors/TEMPLATE_UNAVAILABLE","details":{"url":"https://github.com/whiskcloud/shop/archive/refs/tags/2026.10.10-d6839a41.tar.gz"}}}
```

## LOCAL_DOCKER_UNAVAILABLE

Status: - · Surface: cli

When: `whisk dev` needs Docker with the compose plugin to start Postgres, the workflow engine and
the local edge, and Docker is not installed, not running, or has no compose plugin. Nothing was
started. The CLI exits 1.

Fix: Install Docker Desktop or Docker Engine with the compose plugin and start it, then run
`whisk dev` again. Without Docker, run the app under `whisk-stub` (`contract/cmd/whisk-stub`)
with a Postgres of your own. Retrying without Docker does not help.

```json
{"error":{"code":"LOCAL_DOCKER_UNAVAILABLE","message":"docker compose version: exec: \"docker\": executable file not found in $PATH","fix":"Install Docker Desktop or Docker Engine with the compose plugin and start it, then run whisk dev again; or run the app under whisk-stub with your own Postgres. Retrying without Docker will not help.","docs":"https://skill.whisk.run/errors/LOCAL_DOCKER_UNAVAILABLE","details":{}}}
```

## DEV_STACK_FAILED

Status: - · Surface: cli

When: `whisk dev` found Docker but `docker compose up` for the local stack in `.whisk/dev/`
failed: a port it needs is taken, an image could not be pulled, or a container would not start.
`message` carries compose's own words. The CLI exits 1.

Fix: Check that Docker is running and that the ports in `.whisk/dev/compose.yaml` are free, then
run `whisk dev` again. `whisk dev --down` resets the stack; `--down --wipe` also deletes its
database.

```json
{"error":{"code":"DEV_STACK_FAILED","message":"docker compose up: Bind for 127.0.0.1:5432 failed: port is already allocated","fix":"Check that Docker is running and the ports in .whisk/dev/compose.yaml are free, then run whisk dev again; whisk dev --down resets the stack.","docs":"https://skill.whisk.run/errors/DEV_STACK_FAILED","details":{}}}
```

## DEV_NOT_RUNNING

Status: - · Surface: cli

When: `whisk inbox send` found nothing answering as the local stub at `127.0.0.1:<port+1>`:
`whisk dev` is not running, or was started with another `--port`. Nothing was sent.

Fix: Start the app with `whisk dev` in another terminal, or pass `--port` with the port it was
started on.

```json
{"error":{"code":"DEV_NOT_RUNNING","message":"Nothing answered at http://127.0.0.1:3001/v1/stub/inbox: connection refused","fix":"Start the app with whisk dev in another terminal, or pass --port with the port it was started on.","docs":"https://skill.whisk.run/errors/DEV_NOT_RUNNING","details":{"url":"http://127.0.0.1:3001/v1/stub/inbox"}}}
```

## GIT_TLS_UNTRUSTED

Status: - · Surface: cli

When: `whisk deploy` pushed and git refused the certificate of the platform's git host ("SSL
certificate problem: unable to get local issuer certificate" and the like). On Windows the CLI
first retries the push once with `-c http.sslBackend=schannel`, so Git for Windows verifies with
the Windows certificate store instead of its bundled OpenSSL roots; this code means that retry
failed too, or the machine is not Windows. `details.host` names the host and `details.git` holds
git's last lines.

Fix: On Windows, run `git config --global http.sslBackend schannel` and deploy again. If that
does not help, or elsewhere, an HTTPS-inspecting proxy or antivirus is presenting its own
certificate: add its root to the certificate store git uses (or point `http.sslCAInfo` at a
bundle that includes it), then deploy again.

```json
{"error":{"code":"GIT_TLS_UNTRUSTED","message":"git does not trust the certificate of git.whisk.run.","fix":"Update the system CA certificates. If an HTTPS-inspecting proxy or antivirus is in the path, point git's http.sslCAInfo at a bundle that includes its root certificate, then run whisk deploy again.","docs":"https://skill.whisk.run/errors/GIT_TLS_UNTRUSTED","details":{"host":"git.whisk.run","git":["fatal: unable to access 'https://git.whisk.run/01J/a1.git/': SSL certificate problem: unable to get local issuer certificate"]}}}
```

## GIT_UNPACK_FAILED

Status: - · Surface: cli

When: `whisk clone` received the app's code from the platform's git host and git on this
computer could not unpack or write it ("fetch-pack: invalid index-pack output", "index-pack
failed", a full disk or a folder git cannot write). The CLI has already retried once with
index-pack on one thread and removed the half-made folder. The fault is on the computer, not
the platform. `details.git` holds git's last lines.

Fix: Clone into a folder on a local disk with free space, outside any synced folder. On Windows
this is most often antivirus or OneDrive holding git's files while it unpacks: use a folder such
as `C:\src`, or exclude it from real-time scanning, update Git for Windows, then run `whisk
clone` again.

```json
{"error":{"code":"GIT_UNPACK_FAILED","message":"The platform sent the code, and git on this computer could not unpack it: fatal: fetch-pack: invalid index-pack output","fix":"The platform's side worked; the fault is on this computer. On Windows this is most often antivirus or a synced folder (OneDrive) holding git's files while it unpacks: clone into a local folder outside OneDrive, such as C:\\src, or exclude that folder from real-time scanning, update Git for Windows, then run whisk clone again.","docs":"https://skill.whisk.run/errors/GIT_UNPACK_FAILED","details":{"git":["fatal: fetch-pack: invalid index-pack output"]}}}
```

## GIT_CLONE_FAILED

Status: - · Surface: cli

When: `whisk clone` ran git and git failed in a way the CLI does not recognise as a network,
certificate, sign-in or unpacking problem. It was not retried, and the half-made folder was
removed. `details.git` holds git's last lines.

Fix: Read `details.git`. Check `git version` is 2.30 or newer and the folder is writable, then
run `whisk clone` again. If it fails the same way, send `whisk feedback` with the output.

```json
{"error":{"code":"GIT_CLONE_FAILED","message":"git clone failed (exit 128): fatal: something new","fix":"Read details.git for git's own words. Check git version is 2.30 or newer and the folder is writable, then run whisk clone again; if it fails the same way, send whisk feedback with the output.","docs":"https://skill.whisk.run/errors/GIT_CLONE_FAILED","details":{"git":["fatal: something new"]}}}
```

## TLS_UNTRUSTED

Status: - · Surface: cli

When: the CLI reached the platform's API and refused its certificate (an x509 or certificate
verification error). Retrying cannot fix it. The message names the certificates the CLI trusted.
On Windows and macOS that is the system store, plus any file or directory in `SSL_CERT_FILE` or
`SSL_CERT_DIR`. Elsewhere those variables replace the system's bundle when set. `details.trusts`
is `system`, `env` or `system+env`, `details.cause` is Go's error, and `details.ssl_cert_file`
and `details.ssl_cert_dir` name the variables that were set. `whisk doctor` reports the same code
in its skipped checks.

Fix: An HTTPS-inspecting proxy or antivirus is usually re-signing traffic with a root none of
those hold: add its current root to the system store (or the file the variable names), then run
the command again.

```json
{"error":{"code":"TLS_UNTRUSTED","message":"whisk does not trust the platform's certificate. It is trusting the Windows certificate store and the certificates in SSL_CERT_FILE=C:\\certs\\bundle.pem.","fix":"Neither holds the root that signed it. Something on this machine or network, usually an HTTPS-inspecting proxy or antivirus, is re-signing traffic: add its current root to the Windows certificate store, then run the command again.","docs":"https://skill.whisk.run/errors/TLS_UNTRUSTED","details":{"cause":"tls: failed to verify certificate: x509: certificate signed by unknown authority","ssl_cert_file":"C:\\certs\\bundle.pem","trusts":"system+env"}}}
```

## UNKNOWN_COMMAND

Status: - · Surface: cli

When: the CLI was given a command or flag this build does not have. The usual cause is a CLI
installed before the command shipped while the docs or skill describe the current one.
`details.whisk_cli` is the running version.

Fix: Run `whisk update` to install the CLI the platform serves, then retry. If the command is
still unknown, check the spelling against `whisk --help`.

```json
{"error":{"code":"UNKNOWN_COMMAND","message":"This whisk (2026.12.05-d63e47a) has no such command or flag: unknown command \"db\" for \"whisk\".","fix":"Run whisk update to install the platform's current CLI, then retry; run whisk --help for what this build offers.","docs":"https://skill.whisk.run/errors/UNKNOWN_COMMAND","details":{"whisk_cli":"2026.12.05-d63e47a"}}}
```

## NOT_AN_ERROR_CODE

Status: - · Surface: cli

When: `whisk errors <CODE>` was given the id of one of the app's error groups, a whole number as
`whisk errors` lists them, where it explains a platform error code. `details.show` is the command
that opens the group.

Fix: Run `whisk errors show <id>` to open the group: its stack, the request it was in and its
recent occurrences. Platform error codes are upper snake case, like `BUILD_FAILED`.

```json
{"error":{"code":"NOT_AN_ERROR_CODE","message":"62 is an error group's id, not a platform error code.","fix":"Run whisk errors show 62 to open the group: its stack, the request it was in and its recent occurrences. Platform error codes are upper snake case, like BUILD_FAILED.","docs":"https://skill.whisk.run/errors/NOT_AN_ERROR_CODE","details":{"argument":"62","show":"whisk errors show 62"}}}
```

## CLI_ERROR

Status: - · Surface: cli

When: the CLI failed on this computer for a reason no other code names: a file it could not
read or write, a directory it could not create, a git command that could not start. The
message is the underlying error as the system gave it. A failure to reach the platform, or an
answer that did not come from it, is `PLATFORM_UNAVAILABLE` instead. The CLI exits 1.

Fix: Read the message and fix what it names on this computer (a permission, a full disk, a
missing program); if it names a platform problem, retry with backoff. If it names neither, report
it with `whisk feedback --kind bug --code CLI_ERROR` and the message.

```json
{"error":{"code":"CLI_ERROR","message":"open whisk.yaml: permission denied","fix":"Read the message; if it names a platform problem, retry with backoff.","docs":"https://skill.whisk.run/errors/CLI_ERROR"}}
```

## APP_OUT_OF_MEMORY

Status: - · Surface: container, run

When: the app's previous run was killed with SIGKILL that no stop preceded, which on Whisk means
it used more memory than its container's limit (files in `/tmp` count as memory). The whole
sandbox is killed, so the app itself prints nothing more. At the moment of the
kill the platform writes a line into the app's logs (`whisk logs`, stream `platform`) starting
`whisk: killed at ... for going over its ... memory limit`; the node agent restarts the
container a second later and whisk-init prints this as the first line of the new run. A function
run in progress when it was killed is lost and fails: its run carries this code, with
`details.killed_at`, on `whisk runs` and the run's page. The org's owners are notified of the
first kill of an app, and then at most once per app per 24 hours.

Fix: Reduce the app's peak memory: stream large downloads and uploads instead of buffering them,
keep less in `/tmp` (hydrate only what a run needs, or read it from storage on demand), and
process work in smaller batches. Otherwise give the app Boost (2 GiB of memory, on any plan).

```json
{"error":{"code":"APP_OUT_OF_MEMORY","message":"whisk-init: the previous run was killed with SIGKILL without a stop request, which means it used more than its memory limit of 256 MiB (files in /tmp count as memory).","fix":"Reduce its peak memory (stream large files, keep less in /tmp) or give the app Boost (2 GiB of memory, on any plan).","docs":"https://skill.whisk.run/errors/APP_OUT_OF_MEMORY","details":{}}}
```

## APP_STOP_TIMEOUT

Status: - · Surface: container

When: the platform stopped the app (a deploy replacing it, a sleep, a move) and the app was still
running when its grace ran out after SIGTERM, so whisk-init killed it. whisk-init prints this as
the run's last line and the container ends as stopped. An app that catches SIGTERM and never exits
hits it on every deploy, and the work it was doing is cut off at the kill.

Fix: Exit when SIGTERM arrives: finish or hand back the work in progress, close the server, and
end the process. A handler for SIGTERM that does not end the process keeps it running.

```json
{"error":{"code":"APP_STOP_TIMEOUT","message":"whisk-init: the app did not exit within 28s of SIGTERM, so it was killed.","fix":"Exit when SIGTERM arrives so a deploy or a sleep stops it at once.","docs":"https://skill.whisk.run/errors/APP_STOP_TIMEOUT","details":{}}}
```

## APP_CPU_SLEEP

Status: - · Surface: container

When: an app on a plan that puts busy apps to sleep (Free) used all of its processor share (half
a core on Free) for ten minutes. The platform stops it as the idle sleep does and writes a line
into the app's logs (`whisk logs`, stream `platform`) starting `whisk: put to sleep at ... for
using all of its ... processor share`. The next request wakes it. A function run in progress is
cut off and fails as any interrupted run does. On paid plans a busy app keeps running and the
signal is only recorded for the platform's team.

Fix: Find the loop or heavy job that keeps the app busy, and spread the work out (smaller
batches, a scheduled function that does a little each time). Otherwise move the org to a paid
plan.

```json
{"error":{"code":"APP_CPU_SLEEP","message":"whisk: put to sleep at 09:30:05 UTC for using all of its 0.5 core processor share for ten minutes (APP_CPU_SLEEP). The next request wakes it.","fix":"Find the loop or heavy job that keeps it busy, spread the work out, or move to a paid plan, where a busy app keeps running.","docs":"https://skill.whisk.run/errors/APP_CPU_SLEEP","details":{}}}
```

## APP_MEMORY_RESTARTED

Status: - · Surface: container (a platform line in the app's logs)

When: the app's memory stayed at 92 % of its container's limit or more for ten minutes, so the
platform started a new copy of the live release and let it take over before the old one stopped.
No request was turned away. It happens at most once every six hours for one app; past that the app
runs on and is killed at its limit with `APP_OUT_OF_MEMORY`. The owners hear at most once a day.

Fix: Find what keeps growing (a cache or list that never shrinks, listeners added on every request,
large files read whole) with `whisk apps info` and the memory chart, or give the app Boost.

```json
{"error":{"code":"APP_MEMORY_RESTARTED","message":"Started again at 12:00:00 UTC because its memory stayed at 94% of its 512 MiB limit since 11:50 UTC.","fix":"Find what keeps growing with whisk apps info and the memory chart, or give the app Boost.","docs":"https://skill.whisk.run/errors/APP_MEMORY_RESTARTED"}}
```

## APP_MEMORY_HIGH

Status: - · Surface: container

When: the app's memory, or its peak since it started, reached 85 % of its container's limit
(files in `/tmp` count as memory). whisk-init prints it into the app's log with the numbers, at
most every ten minutes. Nothing is stopped yet; above the limit the app is killed at once with
`APP_OUT_OF_MEMORY`.

Fix: Reduce the app's peak memory before it reaches the limit: stream large downloads and
uploads instead of buffering them, keep less in `/tmp` (hydrate only what a run needs, or read it
from storage on demand), and process work in smaller batches. Otherwise move the org to a plan
with more memory.

```json
{"error":{"code":"APP_MEMORY_HIGH","message":"whisk-init: the app is using 230 MiB (peak 240 MiB, 93%) of its memory limit of 256 MiB, and files in /tmp count as memory.","fix":"Reduce its peak memory (stream large files, keep less in /tmp) or give the app Boost (2 GiB of memory, on any plan).","docs":"https://skill.whisk.run/errors/APP_MEMORY_HIGH","details":{}}}
```

## INIT_CONFIG

Status: - · Surface: container

When: whisk-init has no app command, an invalid option, or a non-positive timeout or grace.

Fix: Correct the node-generated invocation; durations use Go syntax such as `28s`.

```json
{"error":{"code":"INIT_CONFIG","message":"whisk-init: invalid startup configuration.","fix":"Correct the command and positive timeout/grace durations.","docs":"https://skill.whisk.run/errors/INIT_CONFIG","details":{}}}
```

## INIT_PROCESS

Status: - · Surface: container

When: the runtime cannot enable child subreaping.

Fix: Check runtime support for PR_SET_CHILD_SUBREAPER; do not start without child reaping.

```json
{"error":{"code":"INIT_PROCESS","message":"whisk-init: cannot enable child reaping.","fix":"Check the container runtime configuration.","docs":"https://skill.whisk.run/errors/INIT_PROCESS","details":{}}}
```

## INIT_EXEC

Status: - · Surface: container

When: the image command, or a Promoted app's worker command, is missing, cannot be resolved in
PATH, or cannot be executed. A worker that cannot start is tried again with the backoff of a
worker that exited; the app keeps running.

Fix: Correct the image command or the worker's command in whisk.yaml, the interpreter, PATH and
executable permissions. "Operation not permitted" is a program carrying a file capability: remove
the Dockerfile's `setcap` step.

```json
{"error":{"code":"INIT_EXEC","message":"whisk-init: cannot execute app.","fix":"Check the image command, PATH and executable permissions.","docs":"https://skill.whisk.run/errors/INIT_EXEC","details":{}}}
```

## INIT_SECRETS

Status: - · Surface: container

When: the secrets response is malformed, oversized, has an unsupported version or contains an
unrecognised error. Values, paths and upstream error text are not echoed.

Fix: Check node/init protocol compatibility and restart with a fresh token.

```json
{"error":{"code":"INIT_SECRETS","message":"whisk-init: invalid secrets response.","fix":"Check node/init protocol compatibility and issue a fresh start token.","docs":"https://skill.whisk.run/errors/INIT_SECRETS","details":{}}}
```

## INIT_SECRET_FILES

Status: - · Surface: container

When: a declared secret file cannot be created privately under /run/secrets.

Fix: Provide an app-owned 0700 tmpfs directory with no existing destination files.

```json
{"error":{"code":"INIT_SECRET_FILES","message":"whisk-init: cannot write private secret files.","fix":"Check ownership, permissions and available space under /run/secrets.","docs":"https://skill.whisk.run/errors/INIT_SECRET_FILES","details":{}}}
```

## INIT_NO_TOKEN

Status: - · Surface: container

When: whisk-init found no container token at start. A platform fault; the container is
restarted with a fresh token.

Fix: Nothing. The platform restarts the container.

```json
{"error":{"code":"INIT_NO_TOKEN","message":"whisk-init: no container token was provided; refusing to start.","fix":"No action; the platform restarts the container with a new token.","docs":"https://skill.whisk.run/errors/INIT_NO_TOKEN","details":{}}}
```

## TOKEN_INVALID

Status: - · Surface: container

When: the container's secrets token was not recognised by the node, for example after it
expired during a very slow image start.

Fix: Nothing; the container restarts with a fresh token. If the app's image takes minutes to
start, reduce its start time.

```json
{"error":{"code":"TOKEN_INVALID","message":"whisk-init: the secrets token was not accepted.","fix":"No action; the platform restarts the container with a new token.","docs":"https://skill.whisk.run/errors/TOKEN_INVALID","details":{}}}
```

## DEPLOY_NOT_LIVE

Status: - · Surface: node

When: a container of a deploy that is no longer meant to run, such as the previous version's
container after a deploy switched to a new one, stopped and asked for a token to start again.
The platform does not start it again; the live deploy keeps serving.

Fix: Nothing; the live deploy serves the app. Run `whisk deploy` only if no deploy of the app
is live.

```json
{"error":{"code":"DEPLOY_NOT_LIVE","message":"This container's deploy was replaced, so it is not started again.","fix":"No action; the live deploy serves the app.","docs":"https://skill.whisk.run/errors/DEPLOY_NOT_LIVE","details":{"deploy_id":"dep_7f3a"}}}
```

## TOKEN_ALREADY_USED

Status: - · Surface: container

When: a second secrets fetch was attempted with a container token that was already used. This
is either a restart race or something inside the container trying to fetch secrets again, which
is reported to the platform's team as a security signal.

Fix: If the app itself connects to `/run/whisk/secrets.sock`, stop: secrets are already in the
environment. Otherwise no action.

```json
{"error":{"code":"TOKEN_ALREADY_USED","message":"whisk-init: secrets token already used; refusing to start.","fix":"Read secrets from the environment. Nothing in the app should connect to the secrets socket.","docs":"https://skill.whisk.run/errors/TOKEN_ALREADY_USED","details":{}}}
```

## UPSTREAM_UNAVAILABLE

Status: - · Surface: container

When: the node could not reach the control plane to fetch secrets within 30 seconds. whisk-init
exits so the platform retries.

Fix: Nothing; the container is restarted automatically. Persistent occurrences page the
platform's team.

```json
{"error":{"code":"UPSTREAM_UNAVAILABLE","message":"whisk-init: platform unavailable, exiting so the platform can retry.","fix":"No action; the container restarts automatically.","docs":"https://skill.whisk.run/errors/UPSTREAM_UNAVAILABLE","details":{}}}
```

## DISK_CRITICAL

Status: - · Surface: deploy, node

When: the server had too little disk to start a container or ready an image. The deploy that hit
it fails as `PLATFORM_DEPLOY_FAILED` with this code as `details.cause_code`; the previous deploy
stays live.

Fix: Nothing on the tenant's side. Retry the deploy in a few minutes.

```json
{"error":{"code":"DISK_CRITICAL","message":"This could not be done just now.","fix":"Retry in a few minutes. See https://whisk.run/status.","docs":"https://skill.whisk.run/errors/DISK_CRITICAL","details":{}}}
```

## POSTGRES_DOWN

Status: - · Surface: deploy, node

When: the database server did not answer, so a container start, a migration or a database
creation was refused. Running containers are untouched.

Fix: Nothing on the tenant's side. Retry the deploy in a few minutes.

```json
{"error":{"code":"POSTGRES_DOWN","message":"This could not be done just now.","fix":"Retry in a few minutes. See https://whisk.run/status.","docs":"https://skill.whisk.run/errors/POSTGRES_DOWN","details":{}}}
```

## IMAGE_NO_COMMAND

Status: - · Surface: deploy, node

When: the built image has neither an ENTRYPOINT nor a CMD, so there is nothing for whisk-init to run.

Fix: Add a CMD (or ENTRYPOINT) to the Dockerfile that starts the server on PORT, or remove the Dockerfile so Railpack builds one.

```json
{"error":{"code":"IMAGE_NO_COMMAND","message":"The image for job-tracker defines no command to run.","fix":"Add a CMD line, such as CMD node dist/index.js or your server start command, to the Dockerfile and deploy again.","docs":"https://skill.whisk.run/errors/IMAGE_NO_COMMAND","details":{"image":"01J.../01J...@sha256:..."}}}
```

## COMMAND_NOT_RUNNABLE

Status: - · Surface: deploy, node

When: the container's command could not be run at all: the `run` or `migrate` command in whisk.yaml, or the image's ENTRYPOINT or CMD, is not in the image, is not executable, or is built for another CPU. Nothing of the app ran; a migration changed nothing. The runtime's words are in message.

Fix: Make the command exist in the image and be executable: install the tool the command names (for example add prisma to dependencies rather than devDependencies, or call it through npx), use its full path, chmod +x a script, or build for linux/amd64. Deploy again.

```json
{"error":{"code":"COMMAND_NOT_RUNNABLE","message":"The migration did not run: the image has no \"prisma\" on its PATH, so the command could not be started. Nothing ran, so the database is as it was.","fix":"Make the command exist in the image and be executable, then deploy again.","docs":"https://skill.whisk.run/errors/COMMAND_NOT_RUNNABLE","details":{"fault":"app","step":"migrate","command":"prisma migrate deploy"}}}
```

## CONTAINER_START_FAILED

Status: - · Surface: deploy, node

When: the container could not be started. The reason is in message; the container's first log lines, when any, are in details.

Fix: Read the message and the log lines. A command the image cannot run is COMMAND_NOT_RUNNABLE instead.

```json
{"error":{"code":"CONTAINER_START_FAILED","message":"job-tracker could not start: exec /app/start: permission denied.","fix":"Make the start command executable in the image (chmod +x in the Dockerfile) and deploy again.","docs":"https://skill.whisk.run/errors/CONTAINER_START_FAILED","details":{"log_tail":["exec /app/start: permission denied"]}}}
```

## CONTAINER_NOT_FOUND

Status: - · Surface: node

When: the container an operation named no longer exists, for example after the app was moved.

Fix: Whisk redeploys the last live build; retry the operation once the deploy is live.

```json
{"error":{"code":"CONTAINER_NOT_FOUND","message":"The container for job-tracker no longer exists.","fix":"Wait for the redeploy, then retry.","docs":"https://skill.whisk.run/errors/CONTAINER_NOT_FOUND","details":{"container_id":"3f2a..."}}}
```

## TOKEN_MALFORMED

Status: - · Surface: node, container

When: a container presented something on the secrets socket that is not a 32-byte base64url token, so the node answered without looking anything up.

Fix: Nothing to do in the app: whisk-init writes the token. If it recurs, the token file was altered inside the container; report it.

```json
{"error":{"code":"TOKEN_MALFORMED","message":"The token presented on the secrets socket was not a Whisk token.","fix":"Restart the container; if it recurs, report it to Whisk.","docs":"https://skill.whisk.run/errors/TOKEN_MALFORMED","details":{}}}
```

## WAKE_TIMEOUT

Status: 504 · Surface: edge, node

When: a sleeping app was asked to wake and its container did not reach a healthy state within the wake timeout (60 seconds). The edge shows the platform's timeout page; the node reports the wake.

Fix: Retry in a moment. An app that regularly takes longer than a few seconds to answer its health route should start faster (rule 9 of the app rules) or be always_on.

```json
{"error":{"code":"WAKE_TIMEOUT","message":"Starting job-tracker took too long.","fix":"Retry in a moment. If it keeps timing out, make the app start faster or set always_on in whisk.yaml.","docs":"https://skill.whisk.run/errors/WAKE_TIMEOUT","details":{"app":"job-tracker","retry_after":5}}}
```

## WAKE_FAILED

Status: 500 · Surface: edge, node

When: a sleeping app was asked to wake and its container could not be started at all (the
image is gone from the node, the container would not create, or its network or secrets could
not be prepared), as opposed to starting and not becoming healthy (`WAKE_TIMEOUT`). The edge
shows the platform's error page.

Fix: Run `whisk status` and `whisk logs`; if the app stays unreachable, run `whisk deploy`
again, which places a fresh container.

```json
{"error":{"code":"WAKE_FAILED","message":"The container for job-tracker could not be started: image not present on the node.","fix":"Run whisk deploy if the app stays unreachable.","docs":"https://skill.whisk.run/errors/WAKE_FAILED","details":{}}}
```

## FORBIDDEN

Status: 403 · Surface: node

When: something other than the edge on the same node, or other than the platform's mesh, called
one of the node agent's own endpoints (the wake call, the metrics, a test endpoint). An app or
an agent never meets it: the node agent listens only inside the platform.

Fix: Nothing to do in an app. Call the platform through the API or the app's hostname; the
node agent's endpoints are for the edge and the control plane only.

```json
{"error":{"code":"FORBIDDEN","message":"Only the edge on this node may call the node agent.","fix":"Call the platform through the API or the app's hostname; the node agent answers only the edge and the mesh.","docs":"https://skill.whisk.run/errors/FORBIDDEN","details":{}}}
```

## FREE_CAPACITY_BUSY

Status: 503 · Surface: edge, node, deploy

When: an app on the Free plan had to start (a wake, or a deploy's new container) and the free
apps on its node already use all the memory set aside for them. To make room the node puts to
sleep the free apps used least recently, but none that had a request in the last minute; this
answer means every one of them is busy right now. Nothing is wrong with the app. A browser sees
the app's starting page, which tries again by itself every few seconds; any other client gets
this body with `Retry-After`. A deploy that meets it fails with this code, and the live deploy
keeps serving. Apps on a paid plan never wait for this.

Fix: Retry in a few seconds, or move the app to a paid plan so it never waits.

```json
{"error":{"code":"FREE_CAPACITY_BUSY","message":"Free apps are busy right now, so job-tracker has to wait a few seconds to start.","fix":"Retry in a few seconds, or move the app to a paid plan so it never waits.","docs":"https://skill.whisk.run/errors/FREE_CAPACITY_BUSY","details":{"app":"job-tracker","retry_after":5}}}
```

## INVALID_ARGUMENT

Status: - · Surface: node

When: the control plane sent the node a request it could not act on: a missing request_id, an empty image, an app id that is not a ULID, a malformed restore target. This is a platform bug, never a tenant's.

Fix: Nothing a tenant sends causes this. If it reaches you, report it with `whisk feedback
--kind bug --code INVALID_ARGUMENT`, naming the request id or the deploy id it came with.

```json
{"error":{"code":"INVALID_ARGUMENT","message":"StartContainer was called without an image.","fix":"Report it with whisk feedback --kind bug --code INVALID_ARGUMENT and the request id.","docs":"https://skill.whisk.run/errors/INVALID_ARGUMENT","details":{"field":"image"}}}
```

## DATABASE_FAILED

Status: - · Surface: deploy, node

When: an app's database, role or cache could not be prepared, rotated or dropped. On a deploy it
arrives as `PLATFORM_DEPLOY_FAILED` with this code as `details.step_code`, `details.step`
(`database` or `cache`) and `details.cause_code` for the part that failed. No password is ever
included.

Fix: Nothing in the app causes this. Run `whisk deploy` again later; if it fails the same way,
report it with `whisk feedback --kind bug --code DATABASE_FAILED`, naming the deploy id.

```json
{"error":{"code":"DATABASE_FAILED","message":"The app's database could not be prepared.","fix":"Nothing in the app causes this. Run whisk deploy again later; if it fails the same way, report the deploy id with whisk feedback.","docs":"https://skill.whisk.run/errors/DATABASE_FAILED","details":{"step":"database"}}}
```

## REHEARSAL_NO_ROOM

Status: - · Surface: deploy, node

When: an update was to be rehearsed on a private copy of the app's live data, and the server
holding the app's database had too little disk for the copy beside everything else. It arrives
as `PLATFORM_DEPLOY_FAILED` with this code as `details.cause_code` and `details.step`
`rehearse`. Nothing ran on the live data, which is unchanged, and the previous deploy is still
live. The platform's team is told.

Fix: Nothing in the app causes this. Run `whisk deploy` again later; if it stops the same way,
report the deploy id with `whisk feedback`.

```json
{"error":{"code":"REHEARSAL_NO_ROOM","message":"There was no room for a copy of the app's data to rehearse the update on. Nothing ran on the live data.","fix":"Nothing in the app causes this. Run whisk deploy again later; if it stops the same way, report the deploy id with whisk feedback.","docs":"https://skill.whisk.run/errors/REHEARSAL_NO_ROOM","details":{"step":"rehearse"}}}
```

## REHEARSAL_GONE

Status: - · Surface: deploy, node

When: the private copy an update was being rehearsed on was dropped before the rehearsal
ended, as when it outlived the time a copy is kept. It arrives as `PLATFORM_DEPLOY_FAILED` with
this code as `details.cause_code` and `details.step` `rehearse`. Nothing ran on the live data,
which is unchanged, and the previous deploy is still live.

Fix: Run `whisk deploy` again: the update is rehearsed on a new copy.

```json
{"error":{"code":"REHEARSAL_GONE","message":"The copy of the app's data the update was rehearsed on was dropped before the rehearsal ended. Nothing ran on the live data.","fix":"Run whisk deploy again: the update is rehearsed on a new copy.","docs":"https://skill.whisk.run/errors/REHEARSAL_GONE","details":{"step":"rehearse"}}}
```

## ENGINE_UNAVAILABLE

Status: - · Surface: deploy, node

When: a shop's deploy (`commerce: medusa`) was to have its API answered by Whisk's commerce
server, and the machine it was placed on could not answer it there. It arrives as
`PLATFORM_DEPLOY_FAILED` with this code as `details.cause_code`. Nothing of the shop changed, and
the version that was live is still live.

Fix: Nothing in the app causes this. Run `whisk deploy` again later; if it fails the same way,
report the deploy id with `whisk feedback`.

```json
{"error":{"code":"ENGINE_UNAVAILABLE","message":"The shop's API could not be answered on the machine this deploy was placed on, so the deploy stopped. The version that was live is still live.","fix":"Run whisk deploy again later; if it fails the same way, report the deploy id with whisk feedback.","docs":"https://skill.whisk.run/errors/ENGINE_UNAVAILABLE","details":{"step":"start"}}}
```

## CONTENT_ENGINE_UNAVAILABLE

Status: - · Surface: deploy, node

When: a site's deploy (`content: payload`) was to have its site editor answered by Whisk's
content server, and the machine it was placed on could not answer it there. It arrives as
`PLATFORM_DEPLOY_FAILED` with this code as `details.cause_code`. Nothing of the site changed, and
the version that was live is still live.

Fix: Nothing in the app causes this. Run `whisk deploy` again later; if it fails the same way,
report the deploy id with `whisk feedback`.

```json
{"error":{"code":"CONTENT_ENGINE_UNAVAILABLE","message":"The site's editor could not be answered on the machine this deploy was placed on, so the deploy stopped. The version that was live is still live.","fix":"Run whisk deploy again later; if it fails the same way, report the deploy id with whisk feedback.","docs":"https://skill.whisk.run/errors/CONTENT_ENGINE_UNAVAILABLE","details":{"step":"start"}}}
```

## SUITE_NOT_FROM_EDGE

Status: 403 · Surface: edge

When: a request reached Whisk's suite server for a books app (`suite: books`) from somewhere other than Whisk's edge or the app's own containers.

Fix: Reach the app at its own address.

```json
{"error":{"code":"SUITE_NOT_FROM_EDGE","message":"The suite engine answers Whisk's edge and the app's own network alone.","fix":"Reach the app at its own address.","docs":"https://skill.whisk.run/errors/SUITE_NOT_FROM_EDGE","details":{}}}
```

## SUITE_NO_APP

Status: 400 · Surface: edge

When: a request reached Whisk's suite server without naming the app it is for.

Fix: Reach the app at its own address.

```json
{"error":{"code":"SUITE_NO_APP","message":"The request names no app the suite engine could serve.","fix":"Reach the app at its own address.","docs":"https://skill.whisk.run/errors/SUITE_NO_APP","details":{}}}
```

## SUITE_APP_UNKNOWN

Status: 404 · Surface: edge

When: a request reached Whisk's suite server for an app it does not answer on that machine, such as one whose newest deploy is still starting.

Fix: Deploy the app again so Whisk places it.

```json
{"error":{"code":"SUITE_APP_UNKNOWN","message":"This app is not served by the suite engine on this machine.","fix":"Deploy the app again so Whisk places it.","docs":"https://skill.whisk.run/errors/SUITE_APP_UNKNOWN","details":{}}}
```

## SUITE_APP_UNAVAILABLE

Status: 503 · Surface: edge

When: Whisk's suite server could not open a books app just now, for example because its database did not answer.

Fix: Try again in a minute.

```json
{"error":{"code":"SUITE_APP_UNAVAILABLE","message":"The app could not be opened just now.","fix":"Try again in a minute.","docs":"https://skill.whisk.run/errors/SUITE_APP_UNAVAILABLE","details":{}}}
```

## SUITE_APP_BUSY

Status: 429 · Surface: edge

When: a books app is answering as many requests as it may at once on Whisk's suite server. Other apps are not slowed by it. `Retry-After` says when to try again.

Fix: Try again in a second.

```json
{"error":{"code":"SUITE_APP_BUSY","message":"The app is answering as many requests as it may at once.","fix":"Try again in a second.","docs":"https://skill.whisk.run/errors/SUITE_APP_BUSY","details":{}}}
```

## ENGINE_SHOP_BUSY

Status: 503 · Surface: edge

When: a shop whose API Whisk's commerce server answers (`commerce: medusa`) is answering as many
requests as it may at once. Other shops are not slowed by it. `Retry-After` says when to try again.

Fix: Try again in a second.

```json
{"error":{"code":"ENGINE_SHOP_BUSY","message":"The shop is answering as many requests as it can at once.","fix":"Try again in a second.","docs":"https://skill.whisk.run/errors/ENGINE_SHOP_BUSY","details":{}}}
```

## ENGINE_SHOP_UNAVAILABLE

Status: 503 · Surface: edge

When: a shop whose API Whisk's commerce server answers (`commerce: medusa`) could not be opened
just now: its database or its settings could not be reached.

Fix: Try again shortly; if it keeps failing, the engine's log names the cause.

```json
{"error":{"code":"ENGINE_SHOP_UNAVAILABLE","message":"The shop cannot answer right now.","fix":"Try again shortly; if it keeps failing, the engine's log names the cause.","docs":"https://skill.whisk.run/errors/ENGINE_SHOP_UNAVAILABLE","details":{}}}
```

## ENGINE_SHOP_UNKNOWN

Status: 404 · Surface: edge

When: Whisk's commerce server was asked for a shop it does not answer: the address's app is not a
shop (`commerce: medusa`) deployed on that machine, as for a moment while a deploy moves it.

Fix: Check the address; a shop answers once its app is deployed with the commerce engine.

```json
{"error":{"code":"ENGINE_SHOP_UNKNOWN","message":"No shop answers at this address.","fix":"Check the address; a shop answers once its app is deployed with the commerce engine.","docs":"https://skill.whisk.run/errors/ENGINE_SHOP_UNKNOWN","details":{}}}
```

## ENGINE_EDGE_ONLY

Status: 403 · Surface: edge

When: Whisk's commerce server was reached other than through a shop's own address.

Fix: Send the request to the shop's address; the engine is not reachable directly.

```json
{"error":{"code":"ENGINE_EDGE_ONLY","message":"The commerce engine answers only through the shop's own address.","fix":"Send the request to the shop's address; the engine is not reachable directly.","docs":"https://skill.whisk.run/errors/ENGINE_EDGE_ONLY","details":{}}}
```

## CONTENT_NOT_FOUND

Status: 404 · Surface: api

When: a read or change of a site's content named a collection, document, version or file the site
does not have, or a draft asked for by someone outside the business's team.

Fix: Check the collection and id; a draft is found only by the site's team asking with draft=true.

```json
{"error":{"code":"CONTENT_NOT_FOUND","message":"Not Found","fix":"Check the collection and id; a draft is found only by the site's team asking with draft=true.","docs":"https://skill.whisk.run/errors/CONTENT_NOT_FOUND","details":{}}}
```

## CONTENT_FORBIDDEN

Status: 403 · Surface: api

When: someone outside the business's team, or a guest, asked to change a site's content or read
what only the team reads, such as its editors or a document's history.

Fix: Sign in as a member of the business's team; guests and visitors read published content only.

```json
{"error":{"code":"CONTENT_FORBIDDEN","message":"You are not allowed to perform this action.","fix":"Sign in as a member of the business's team; guests and visitors read published content only.","docs":"https://skill.whisk.run/errors/CONTENT_FORBIDDEN","details":{}}}
```

## CONTENT_BAD_QUERY

Status: 400 · Surface: api

When: a read of a site's content sent a query its content API cannot read: a limit, page or depth
that is not a whole number, or a where that names no comparison.

Fix: Write the query as Payload's REST API takes it, such as ?where[path][equals]=/about&depth=2&limit=10.

```json
{"error":{"code":"CONTENT_BAD_QUERY","message":"limit: \"-1\" is not a whole number of 0 or more.","fix":"Write the query as Payload's REST API takes it, such as ?where[path][equals]=/about&depth=2&limit=10.","docs":"https://skill.whisk.run/errors/CONTENT_BAD_QUERY","details":{}}}
```

## CONTENT_INVALID

Status: 400 · Surface: api

When: a change to a site's content left a field that will not do: a required field empty, an
address another page has or the site answers itself, a handle in the wrong shape. `details` names
each field. Nothing was saved.

Fix: Correct each field named in data.errors and save again.

```json
{"error":{"code":"CONTENT_INVALID","message":"The following field is invalid: path","fix":"Correct each field named in data.errors and save again.","docs":"https://skill.whisk.run/errors/CONTENT_INVALID","details":{}}}
```

## CONTENT_UNAVAILABLE

Status: 503 · Surface: api

When: a site's content could not be read or saved just now. Pages keep showing what they last
read. `Retry-After` says when to try again.

Fix: Try again in a few seconds; pages keep showing what they last read meanwhile.

```json
{"error":{"code":"CONTENT_UNAVAILABLE","message":"The site's content cannot be read just now.","fix":"Try again in a few seconds; pages keep showing what they last read meanwhile.","docs":"https://skill.whisk.run/errors/CONTENT_UNAVAILABLE","details":{}}}
```

## CONTENT_TOO_LARGE

Status: 413 · Surface: api

When: a change to a site's content sent more than 4 MB of fields, or a file larger than 100 MB.

Fix: Send a smaller file; pictures are resized by the edge, so send them at their largest useful size.

```json
{"error":{"code":"CONTENT_TOO_LARGE","message":"The file is larger than 100 MB.","fix":"Send a smaller file; pictures are resized by the edge, so send them at their largest useful size.","docs":"https://skill.whisk.run/errors/CONTENT_TOO_LARGE","details":{}}}
```

## CONTENT_BAD_BODY

Status: 400 · Surface: api

When: a change to a site's content was not a JSON object, or a file was sent without its fields as
JSON in _payload.

Fix: Send the document's fields as a JSON object, or a file with its fields as JSON in _payload.

```json
{"error":{"code":"CONTENT_BAD_BODY","message":"The change is not a JSON object.","fix":"Send the document's fields as a JSON object, or a file with its fields as JSON in _payload.","docs":"https://skill.whisk.run/errors/CONTENT_BAD_BODY","details":{}}}
```

## CONTENT_FILE_TYPE

Status: 400 · Surface: api

When: a file sent to a site's media library is not a picture, a PDF or MP4 or WebM video. Nothing
was kept.

Fix: Send the file as one of those.

```json
{"error":{"code":"CONTENT_FILE_TYPE","message":"The media library keeps pictures, PDFs and MP4 or WebM video.","fix":"Send the file as one of those.","docs":"https://skill.whisk.run/errors/CONTENT_FILE_TYPE","details":{}}}
```

## CONTENT_UPLOAD_FAILED

Status: 502 · Surface: api

When: a file sent to a site's media library could not be kept, or the upload's scan refused it. No
document was made for it.

Fix: Try again; a file the platform's scan refuses is not kept.

```json
{"error":{"code":"CONTENT_UPLOAD_FAILED","message":"The file could not be kept.","fix":"Try again; a file the platform's scan refuses is not kept.","docs":"https://skill.whisk.run/errors/CONTENT_UPLOAD_FAILED","details":{}}}
```

## CONTENT_NO_UPLOADS

Status: 503 · Surface: api

When: a file was sent to the media library of a site that is not running on Whisk, so it has
nowhere to keep files.

Fix: Deploy the site on Whisk; its files go through the platform's uploads.

```json
{"error":{"code":"CONTENT_NO_UPLOADS","message":"This site has no way to keep files.","fix":"Deploy the site on Whisk; its files go through the platform's uploads.","docs":"https://skill.whisk.run/errors/CONTENT_NO_UPLOADS","details":{}}}
```

## CONTENT_VERSIONS_PARENT

Status: 400 · Surface: api

When: a read of a collection's versions did not name the one document whose history it is.

Fix: Name it: ?where[parent][equals]=<id>.

```json
{"error":{"code":"CONTENT_VERSIONS_PARENT","message":"Versions are read for one document.","fix":"Name it: ?where[parent][equals]=<id>.","docs":"https://skill.whisk.run/errors/CONTENT_VERSIONS_PARENT","details":{}}}
```

## CONTENT_NOT_ORDERED

Status: 400 · Surface: api

When: a move was asked of a collection that is not kept in an order the team drags it to, such as
pages.

Fix: Move entries of a shared list, such as testimonials.

```json
{"error":{"code":"CONTENT_NOT_ORDERED","message":"This collection is not kept in an order of its own.","fix":"Move entries of a shared list, such as testimonials.","docs":"https://skill.whisk.run/errors/CONTENT_NOT_ORDERED","details":{}}}
```

## CONTENT_MOVE_TARGET

Status: 400 · Surface: api

When: a move of a list's entry did not name the entry it goes before or after.

Fix: Send {"before": <id>} or {"after": <id>}.

```json
{"error":{"code":"CONTENT_MOVE_TARGET","message":"A move names the entry it goes before or after.","fix":"Send {\"before\": <id>} or {\"after\": <id>}.","docs":"https://skill.whisk.run/errors/CONTENT_MOVE_TARGET","details":{}}}
```

## CONTENT_NO_SITE

Status: 404 · Surface: edge

When: a site's content was asked for at an address no site on Whisk's content engine answers.

Fix: Check the address; a site's content answers once its app is deployed.

```json
{"error":{"code":"CONTENT_NO_SITE","message":"No site answers at this address.","fix":"Check the address; a site's content answers once its app is deployed.","docs":"https://skill.whisk.run/errors/CONTENT_NO_SITE","details":{}}}
```

## CONTENT_EDGE_ONLY

Status: 403 · Surface: edge

When: Whisk's content engine was reached other than through a site's own address.

Fix: Send the request to the site's address; the engine is not reachable directly.

```json
{"error":{"code":"CONTENT_EDGE_ONLY","message":"The content engine answers only through the site's own address.","fix":"Send the request to the site's address; the engine is not reachable directly.","docs":"https://skill.whisk.run/errors/CONTENT_EDGE_ONLY","details":{}}}
```

## CONTENT_CROSS_SITE

Status: 403 · Surface: api

When: a browser on another site sent a change to a site's content, such as a form on another
page posting to its editor's API while a member of the team was signed in.

Fix: Change the site's content from its own editor at /cms, or from an agent; browsers on other sites cannot.

```json
{"error":{"code":"CONTENT_CROSS_SITE","message":"Changes to the site's content are taken only from the site itself.","fix":"Change the site's content from its own editor at /cms, or from an agent; browsers on other sites cannot.","docs":"https://skill.whisk.run/errors/CONTENT_CROSS_SITE","details":{}}}
```

## CONTENT_BLOCK_INVALID

Status: 503 · Surface: api

When: a file under the site's content/blocks, where a copy of the site adds page blocks of its
own, is not a block: its JSON, its label, or one of its fields' names or types is wrong. The site's
content answers nothing until the file is put right, so no page holds a block its editor cannot show.

Fix: Correct the file under content/blocks as the message says, then deploy again (or restart whisk dev).

```json
{"error":{"code":"CONTENT_BLOCK_INVALID","message":"The site's own blocks cannot be read: blocks/pricing.json: fields[0]: type \"video\" is not one of check, group, link, number, picture, rows, select, text, textarea, words","fix":"Correct the file under content/blocks as the message says, then deploy again (or restart whisk dev).","docs":"https://skill.whisk.run/errors/CONTENT_BLOCK_INVALID","details":{}}}
```

## CONTENT_SITE_BUSY

Status: 503 · Surface: edge

When: a site is answering as many content requests as it may at once. Other sites are not slowed
by it. `Retry-After` says when to try again.

Fix: Try again in a second.

```json
{"error":{"code":"CONTENT_SITE_BUSY","message":"The site is answering as many requests as it can at once.","fix":"Try again in a second.","docs":"https://skill.whisk.run/errors/CONTENT_SITE_BUSY","details":{}}}
```

## CONTENT_SITE_NOT_READY

Status: 503 · Surface: edge

When: a site's content could not be opened just now. `Retry-After` says when to try again.

Fix: Try again shortly; if it keeps failing, the engine's log names the cause.

```json
{"error":{"code":"CONTENT_SITE_NOT_READY","message":"The site's content cannot be opened just now.","fix":"Try again shortly; if it keeps failing, the engine's log names the cause.","docs":"https://skill.whisk.run/errors/CONTENT_SITE_NOT_READY","details":{}}}
```

## SHOP_NOT_READY

Status: 409 · Surface: shop

When: a customer tried to place an order in a shop made from the shop template whose setup is
not done: nobody is named to hear of orders or enquiries, there is no way to pay or no delivery
option, or the business's name is missing. Checkout stays closed until each is done.

Fix: The business finishes setting the shop up in its admin (/app); GET /admin/whisk/setup lists what is missing.

```json
{"error":{"code":"SHOP_NOT_READY","message":"The shop is not taking orders yet.","fix":"The business finishes setting the shop up in its admin (/app); GET /admin/whisk/setup lists what is missing.","docs":"https://skill.whisk.run/errors/SHOP_NOT_READY","details":{}}}
```

## DATABASE_MOVE_FAILED

Status: - · Surface: deploy

When: a deploy needed the app's database moved first, and the move could not finish. It arrives
as `PLATFORM_DEPLOY_FAILED` with this code as `details.step_code`, `details.step`
(`database_move`) and `details.cause_code`. Nothing of the app changed: its database, its
credentials and the version that was live stay where they were. No password is ever included.

Fix: Nothing in the app causes this. Run `whisk deploy` again later; if it fails the same way,
report the deploy id with `whisk feedback`.

```json
{"error":{"code":"DATABASE_MOVE_FAILED","message":"The app's database could not be moved, so it stays where it was.","fix":"Nothing in the app causes this. Run whisk deploy again later; if it fails the same way, report the deploy id with whisk feedback.","docs":"https://skill.whisk.run/errors/DATABASE_MOVE_FAILED","details":{"step":"database_move"}}}
```

## DATABASE_CREDENTIALS_REJECTED

Status: 503 · Surface: api, deploy

When: an environment's database refused the password Whisk holds for it. The password is the
platform's, so nothing in the app causes this. From `whisk db query` and `whisk db schema` it is
the answer itself, with `details.node` and `fault: platform`; on a deploy it is the
`details.cause_code` of a `PLATFORM_DEPLOY_FAILED` whose step code is `MIGRATE_FAILED`. Every
deploy checks the password before it migrates and puts it back in step when it is refused.

Fix: Deploy the app again (`whisk deploy`); the deploy puts the password back in step. If the
answer comes back after that, send it with `whisk feedback`.

```json
{"error":{"code":"DATABASE_CREDENTIALS_REJECTED","message":"The production database refused the password Whisk holds for this environment. This is on Whisk's side, not the app's.","fix":"Deploy the app again: a deploy puts the password back in step. If this answer comes back after that, send it with whisk feedback.","docs":"https://skill.whisk.run/errors/DATABASE_CREDENTIALS_REJECTED","details":{"node":"node1","fault":"platform"}}}
```

## RESTORE_FAILED

Status: - · Surface: deploy, node

When: a point-in-time restore did not complete: the base backup could not be fetched, the temporary instance did not promote, or the dump into the target failed. The temporary instance is stopped and removed and a half-restored database is dropped, so nothing is left behind.

Fix: Read the step and the instance's log tail in details. Retry the restore; the live database
is untouched. If it fails the same way, report it with `whisk feedback --kind bug --code
RESTORE_FAILED` and the restore id.

```json
{"error":{"code":"RESTORE_FAILED","message":"The restore of job-tracker to 2026-09-07T14:13:00Z failed while promoting the temporary instance.","fix":"Retry the restore. If it fails the same way, report it with whisk feedback --kind bug --code RESTORE_FAILED and the restore id; the live database is untouched.","docs":"https://skill.whisk.run/errors/RESTORE_FAILED","details":{"step":"promote","log_tail":["FATAL: recovery target not reached"]}}}
```

## NODE_STATE_FAILED

Status: - · Surface: node

When: a file handed over for scanning, converting or resizing could not be kept while the work
ran. The upload itself is untouched in the store.

Fix: Nothing on the tenant's side. Retry in a few minutes.

```json
{"error":{"code":"NODE_STATE_FAILED","message":"team-photo.jpg could not be resized just now.","fix":"Retry in a few minutes.","docs":"https://skill.whisk.run/errors/NODE_STATE_FAILED","details":{}}}
```

## NOT_A_LEFTOVER

Status: - · Surface: node

When: the platform asked a server to remove a replaced deploy's container it had found still
running, and the server's own reading said otherwise: the container is not an app container of
that deploy, or no container of a later deploy runs the app's traffic beside it. The server
changed nothing, and the app keeps serving.

Fix: Nothing on the tenant's side. The platform reads the server's report again.

```json
{"error":{"code":"NOT_A_LEFTOVER","message":"The container is not a replaced deploy's left running, so it was left as it is.","fix":"Nothing on the tenant's side; the platform reads the server's report again.","docs":"https://skill.whisk.run/errors/NOT_A_LEFTOVER","details":{}}}
```

## DOCKER_FAILED

Status: - · Surface: deploy, node

When: the container's surroundings could not be prepared or cleaned up. A platform fault; a
deploy that meets it fails as `PLATFORM_DEPLOY_FAILED` with this code as `details.cause_code`.

Fix: Nothing on the tenant's side. Retry the deploy in a few minutes.

```json
{"error":{"code":"DOCKER_FAILED","message":"This could not be done just now.","fix":"Retry in a few minutes. See https://whisk.run/status.","docs":"https://skill.whisk.run/errors/DOCKER_FAILED","details":{}}}
```
