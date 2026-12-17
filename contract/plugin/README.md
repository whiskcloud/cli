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

- **The Whisk connector**, at `https://api.whisk.run/mcp`. You sign in to Whisk through OAuth the
  first time a tool is used, and choose the business it acts for. Its tools list, build, deploy,
  check, roll back and restart that business's apps, read their logs, runs and code, and query
  their data. Inviting someone, giving app access, replaying a job and changing data each show
  what will change and wait for your yes. No tool takes a password or API key: you enter those on
  the Whisk dashboard through the link a tool gives you.
- **The build-on-whisk skill**, which tells the assistant how to use those tools.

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

OpenAI's package is a ZIP of this folder, with the files at its root, built once its checks pass:

```
contract/plugin-zip.sh whisk-plugin.zip
```

Claude's directory reads this folder from `whiskcloud/cli` at `contract/plugin`.

A change to the connector's tools needs no new package: both directories read the live server. A
change to anything in this folder is a new version: raise `version` in the manifest it changes.
`go test ./contract/...` checks both manifests against their directories' limits. Reviewer
credentials never go in the package.
