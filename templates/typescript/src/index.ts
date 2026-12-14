import { serve as nodeServe } from "@hono/node-server";
import { serveStatic } from "@hono/node-server/serve-static";
import { httpInstrumentationMiddleware } from "@hono/otel";
import * as Sentry from "@sentry/node";
import { desc, eq } from "drizzle-orm";
import { Hono } from "hono";
import { html, raw } from "hono/html";
import { serve as inngestServe } from "inngest/hono";
import { dbFor, notes, sql } from "./db.js";
import { functions } from "./functions.js";
import { canChange, canSee, enqueue, env, flushSpans, identity, inngest, log, scopeFor } from "./whisk.js";

if (process.env.SENTRY_DSN) Sentry.init({ dsn: process.env.SENTRY_DSN, environment: process.env.WHISK_ENV });

const app = new Hono();
const appName = env("WHISK_APP_NAME", "whisk-typescript");

app.use("*", httpInstrumentationMiddleware());

app.use("*", async (c, next) => {
  const started = Date.now();
  await next();
  const id = identity((n) => c.req.header(n));
  log.info({ request_id: id.requestId, method: c.req.method, path: c.req.path, status: c.res.status, user: id.email, ms: Date.now() - started }, "request");
});

const who = (c: { req: { header: (n: string) => string | undefined } }) => identity((n) => c.req.header(n));

const scriptJSON = (value: unknown) => raw(JSON.stringify(value).replace(/</g, "\\u003c"));

app.get("/", (c) => {
  const id = who(c);
  const me = { appName, name: id.name || id.email || "", signedIn: id.audience !== "anonymous" };
  return c.html(html`<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>${appName}</title><script defer src="/.whisk/analytics.js"></script>
<script id="whisk-me" type="application/json">${scriptJSON(me)}</script>
<div id="app"></div><script type="module" src="/app.js"></script>`);
});
app.get("/app.js", serveStatic({ path: "dist/public/app.js" }));
app.get("/health", async (c) => {
  try {
    await sql`select 1`;
    return c.json({ ok: true });
  } catch (err) {
    return c.json({ ok: false, error: String(err) }, 503);
  }
});

app.get("/notes", async (c) => {
  const id = who(c);
  const scope = scopeFor(id);
  if (scope.kind === "none") return c.json([]);
  const mine = scope.kind === "owner" ? eq(notes.authorId, scope.ownerId) : undefined;
  return c.json(await dbFor(id, (tx) => tx.select().from(notes).where(mine).orderBy(desc(notes.id)).limit(100)));
});
app.post("/notes", async (c) => {
  const id = who(c);
  const authorId = id.userId;
  if (!authorId) return c.json({ error: "a signed-in person is required" }, 403);
  const text = ((await c.req.json().catch(() => ({}))) as { body?: string }).body?.trim();
  if (!text) return c.json({ error: "body is required" }, 400);
  const [note] = await dbFor(id, (tx) => tx.insert(notes).values({ authorId, authorEmail: id.email ?? "", body: text }).returning());
  if (process.env.WHISK_QUEUE_URL && !(process.env.WHISK_ENV ?? "").startsWith("preview:")) {
    await enqueue("note.added", { note_id: note.id }, `note-${note.id}`).catch((err: unknown) =>
      log.warn({ request_id: id.requestId, note_id: note.id, err: String(err) }, "note.added not sent"),
    );
  }
  return c.json(note, 201);
});
app.delete("/notes/:id", async (c) => {
  const id = who(c);
  const noteId = Number(c.req.param("id"));
  if (!Number.isSafeInteger(noteId) || noteId < 1 || noteId > 2147483647) return c.json({ error: "no such note" }, 404);
  return dbFor(id, async (tx) => {
    const [note] = await tx.select().from(notes).where(eq(notes.id, noteId));
    if (!note || !canSee(id, note.authorId)) return c.json({ error: "no such note" }, 404);
    if (!canChange(id, note.authorId)) return c.json({ error: "only its author or an owner or admin can delete it" }, 403);
    await tx.delete(notes).where(eq(notes.id, note.id));
    return c.body(null, 204);
  });
});

const inngestHandler = inngestServe({ client: inngest, functions });
app.on(["GET", "POST", "PUT"], "/.whisk/inngest", (c) => inngestHandler(c));

app.onError((err, c) => {
  Sentry.captureException(err, { tags: { request_id: who(c).requestId } });
  log.error({ request_id: who(c).requestId, err: err.message }, "unhandled error");
  return c.json({ error: "internal error", request_id: who(c).requestId }, 500);
});

const server = nodeServe({ fetch: app.fetch, port: Number(env("PORT", "8080")), hostname: "0.0.0.0" }, (info) =>
  log.info({ port: info.port }, "listening"),
);

const shutdown = () => {
  log.info("shutting down");
  server.close(async () => { await sql.end({ timeout: 5 }); await flushSpans(); process.exit(0); });
  setTimeout(() => process.exit(1), (Number(process.env.WHISK_STOP_GRACE ?? 28) - 2) * 1000).unref();
};
process.on("SIGTERM", shutdown);
process.on("SIGINT", shutdown);
