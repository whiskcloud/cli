# Whisk for Claude, ChatGPT and Codex

Whisk gets a secure web app or website built with AI live, quickly and simply. Describe what you
need, and it goes online at its own web address with HTTPS, sign-in and backups already in place.
Sign in to Whisk once; there are no servers to run and no other services to sign up for.

Build the software your business runs on, such as a CRM, a customer portal, a job tracker or a
quoting tool. Connect the systems you already use, so orders, invoices and customers flow between
them. Rebuild a slow, hacked or out-of-date website as a fast, secure site that keeps every page
address. Once an app is live, ask again to change it, check that it is working, or answer
questions from its data.

## Install

In Claude Code:

```
/plugin marketplace add whiskcloud/cli
/plugin install whisk@whisk
```

In ChatGPT, install Whisk from its directory:
https://chatgpt.com/plugins/plugin_asdk_app_6ae909fd241881918c30131837a57030

In Claude or Codex, connect `https://api.whisk.run/mcp` as a custom connector.

## What it contains and what it sends

- **The Whisk connector**, at `https://api.whisk.run/mcp`. You can build a
  draft before you sign in. For anything else you sign in to Whisk through OAuth the first time it
  is needed, and choose the business it acts for. No tool takes a password or API
  key: you enter those on the Whisk dashboard through the link a tool gives you.
- **The build-on-whisk skill**, which tells the assistant how to use those tools.

## What the tools can do

Most tools only read: they list apps, check deploys and drafts, and read an app's code, logs,
runs, tables and connections. These tools change things:

- **Publish.** `build_draft` runs an app at a private link for seven days, and replaces that draft
  when it builds again. A draft nobody signs up to keep is switched off after seven days and
  deleted seven days later. `deploy_app` puts an app or website live, or
  replaces the live version. `roll_back_app` puts an earlier version back live. `restart_app`
  starts the live version again.
- **Send.** `invite_member` emails an invitation to join the business. `send_feedback` sends a
  message to the Whisk team. `replay_run` runs a failed job again, so whatever that job sends,
  such as emails, is sent again. `call_connection` sends a request to software one of
  the business's apps already connects to, such as Xero, and only a request that app is allowed
  to make; that can create, change or delete something there.
- **Delete or change data.** `query_database` adds, changes or removes rows in an app's database.
  `inbox_addresses` adds or removes the email addresses an app receives mail at.
- **Change access.** `invite_member` adds a person to the business, and `give_app_access` lets a
  person, a group or the whole business open an app.
- **Change settings.** `change_app_settings` changes a live app's settings, such as which other
  apps may call it or whether it stays on, and restarts it with them.

`invite_member`, `give_app_access` and `replay_run`, and `query_database` when it changes or
removes rows, first show what would change and do nothing until you say yes. `call_connection`
makes its request at once; the skill has the assistant ask you first when the request creates,
changes or deletes something. No tool pays for anything on Whisk or changes your plan.

The plugin runs nothing on your computer. It sends what you ask the connector to do, and the app
code the assistant writes for you, to Whisk and nowhere else.

Privacy policy: https://whisk.run/legal/privacy. Terms: https://whisk.run/legal/terms.
Support: https://whisk.run/contact.

## Layout

```
.claude-plugin/plugin.json       Claude's manifest
.mcp.json                        the connector, for Claude
plugin.json                      OpenAI's manifest: listing text and review cases (extensions.com.openai)
mcp.json                         the connector, for OpenAI (OAuth by CIMD)
skills/build-on-whisk/SKILL.md   how to build, check and change apps with the connector's tools
assets/                          logo (light and dark) and composer icon
```

OpenAI's package is a ZIP of this folder, with the files at its root, and Claude's directory
takes `plugin.json`, `README.md`, `.mcp.json` and the skill. Each is built once its checks pass:

```
contract/plugin-zip.sh whisk-plugin.zip
contract/plugin-zip.sh whisk-claude-plugin.zip claude
```

Claude's directory reads this folder from `whiskcloud/cli` at `contract/plugin`.

A change to the connector's tools needs no new package: both directories read the live server. A
change to anything in this folder is a new version: raise `version` in the manifest it changes.
`go test ./contract/...` checks both manifests against their directories' limits. Reviewer
credentials never go in the package.
