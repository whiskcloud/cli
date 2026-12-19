"""The Whisk conventions in one file: identity from headers, JSON logging with the request id,
tracing, the Inngest client wired to the platform, the approval helper, the webhook
deliveries helper and the custom domains helper. Copy this file as-is."""

import base64
import binascii
import datetime as dt
import hashlib
import hmac
import inspect
import json
import logging
import os
import re
import sys
import threading
import urllib.error
import urllib.parse
import urllib.request
from dataclasses import dataclass, field
from typing import Any, Awaitable, Callable, Mapping

import inngest
import structlog
from fastapi import FastAPI, Request
from fastapi.responses import JSONResponse
from opentelemetry import trace
from opentelemetry.exporter.otlp.proto.http.trace_exporter import OTLPSpanExporter
from opentelemetry.instrumentation.fastapi import FastAPIInstrumentor
from opentelemetry.instrumentation.sqlalchemy import SQLAlchemyInstrumentor
from opentelemetry.instrumentation.urllib import URLLibInstrumentor
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import BatchSpanProcessor
from sqlalchemy import Engine

def env(name: str, default: str | None = None) -> str:
    value = os.environ.get(name, default)
    if value is None:
        raise RuntimeError(f"{name} is not set")
    return value

structlog.configure(
    processors=[structlog.processors.add_log_level, structlog.processors.TimeStamper(fmt="iso"), structlog.processors.JSONRenderer()],
    wrapper_class=structlog.make_filtering_bound_logger(logging.INFO),
    logger_factory=structlog.PrintLoggerFactory(sys.stdout),
)
log = structlog.get_logger().bind(app=os.environ.get("WHISK_APP_NAME"))

tracing = TracerProvider() if os.environ.get("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") else None
if tracing:
    tracing.add_span_processor(BatchSpanProcessor(OTLPSpanExporter()))
    trace.set_tracer_provider(tracing)
    URLLibInstrumentor().instrument()

def flush_spans() -> None:
    """Sends the spans still to send, within two seconds: an exporter waits on a traces endpoint
    that is busy or away for as long as it is let, and every update of the app waits for its
    stop. The stop goes on without what it could not send, which is logged."""
    if not tracing:
        return
    flushing = threading.Thread(target=tracing.shutdown, daemon=True)
    flushing.start()
    flushing.join(2)
    if flushing.is_alive():
        log.warning("spans not sent before the stop", err="not sent within 2 seconds")

def trace_app(app: FastAPI, engine: Engine) -> None:
    """Server spans for the app's requests, continuing the edge's traceparent so a trace's id is
    the request id, and client spans for the engine's SQL. Nothing without tracing."""
    if tracing:
        FastAPIInstrumentor.instrument_app(app, tracer_provider=tracing, exclude_spans=["receive", "send"])
        SQLAlchemyInstrumentor().instrument(engine=engine, tracer_provider=tracing)

@dataclass(frozen=True)
class Agent:
    """The coding agent a request comes from: its name (Claude) and its stable id."""

    id: str
    name: str

@dataclass(frozen=True)
class Identity:
    """Who the platform says is calling. Only the X-Whisk-* headers are trusted. A coding agent
    acting for a person arrives as that person, with agent set; agent is None otherwise."""

    audience: str = "anonymous"
    user_id: str | None = None
    email: str | None = None
    name: str | None = None
    org: str | None = None
    groups: tuple[str, ...] = field(default_factory=tuple)
    roles: tuple[str, ...] = field(default_factory=tuple)
    request_id: str = ""
    agent: Agent | None = None

    def has_role(self, *roles: str) -> bool:
        return any(r in self.roles for r in roles)

def _list(value: str | None) -> tuple[str, ...]:
    return tuple(p for p in (value or "").split(",") if p)

def identity(headers: Mapping[str, str]) -> Identity:
    h = {k.lower(): v for k, v in headers.items()}
    return Identity(
        audience=h.get("x-whisk-audience", "anonymous"),
        user_id=h.get("x-whisk-user-id"),
        email=h.get("x-whisk-email"),
        name=h.get("x-whisk-name"),
        org=h.get("x-whisk-org"),
        groups=_list(h.get("x-whisk-groups")),
        roles=_list(h.get("x-whisk-roles")),
        request_id=h.get("x-whisk-request-id", ""),
        agent=Agent(id=h.get("x-whisk-agent-id", ""), name=h["x-whisk-agent"]) if h.get("x-whisk-agent") else None,
    )

@dataclass(frozen=True)
class Scope:
    kind: str
    owner_id: str | None = None

def scope_for(who: Identity) -> Scope:
    if not who.user_id:
        return Scope("none")
    if who.audience == "team":
        return Scope("all")
    if who.audience == "customer":
        return Scope("owner", who.user_id)
    return Scope("none")

def in_scope(scope: Scope, owner_id: str) -> bool:
    return scope.kind == "all" or (scope.kind == "owner" and owner_id != "" and scope.owner_id == owner_id)

def can_see(who: Identity, owner_id: str) -> bool:
    return in_scope(scope_for(who), owner_id)

def can_change(who: Identity, owner_id: str) -> bool:
    """A customer their own records; on the team, the record's owner or an owner or admin."""
    return can_see(who, owner_id) and (who.audience != "team" or owner_id == who.user_id or who.has_role("owner", "admin"))

def whisk_headers(headers: Mapping[str, str]) -> dict[str, str]:
    return {k.lower(): v for k, v in headers.items() if k.lower().startswith("x-whisk-")}

client = inngest.Inngest(
    app_id=env("WHISK_APP_NAME", "whisk-python"),
    event_key=os.environ.get("WHISK_INNGEST_EVENT_KEY"),
    signing_key=os.environ.get("WHISK_INNGEST_SIGNING_KEY"),
    api_base_url=os.environ.get("WHISK_INNGEST_URL"),
    event_api_base_url=os.environ.get("WHISK_INNGEST_URL"),
    is_production=os.environ.get("WHISK_DEV") != "1",
)

def approval(step: inngest.StepSync, run_id: str, name: str, *, to: str, title: str, data: Any = None, timeout: dt.timedelta = dt.timedelta(days=7)) -> dict[str, Any]:
    """Pause the run until a human decides. Sends whisk/approval.requested in a step named
    `<name>/request`, waits in a step named `name` for whisk/approval.decided with the same
    approval id. Returns {approval_id, decision, actor, at, note}; decision is expired on timeout."""
    approval_id = f"{run_id}:{name}"
    step.send_event(f"{name}/request", inngest.Event(name="whisk/approval.requested", data={"approval_id": approval_id, "to": to, "title": title, "data": data, "run_id": run_id}))
    decided = step.wait_for_event(name, event="whisk/approval.decided", if_exp=f'async.data.approval_id == "{approval_id}"', timeout=timeout)
    return dict(decided.data) if decided else {"approval_id": approval_id, "decision": "expired"}

def enqueue(name: str, data: Any, dedupe_key: str | None = None) -> dict[str, Any]:
    """Send an event through the platform queue with the service token."""
    body = json.dumps({"name": name, "data": data, "dedupe_key": dedupe_key}).encode()
    req = urllib.request.Request(env("WHISK_QUEUE_URL"), data=body, method="POST", headers={"Content-Type": "application/json", "Authorization": f"Bearer {env('WHISK_SERVICE_TOKEN')}"})
    with urllib.request.urlopen(req, timeout=10) as resp:
        return json.loads(resp.read())

def sign_media(paths: list[str], expires_in: int | None = None) -> dict[str, Any]:
    """Ask the platform, with the service token, for signed links to private uploads, for an
    app that signs its people in itself (skill section 9, "Signed links"). Write each address as
    the page would for someone signed in to Whisk: "/.whisk/img/<id>?w=800" for an image,
    "/.whisk/media/<id>" (or ".../embed", ".../poster.jpg") for video and audio. Answers
    {"expires_at", "links": [{"id", "path", "url"}]}, one link per path in the same order. Each
    link works for anyone holding it, with no sign-in, until it expires (expires_in seconds, an
    hour unless given, twelve hours at most), so check that the person may see the file first
    and sign links when the page is drawn rather than storing them. Server side only."""
    url = re.sub(r"/events$", "/uploads/links", env("WHISK_QUEUE_URL"))
    body = json.dumps({"paths": paths, "expires_in": expires_in or 0}).encode()
    req = urllib.request.Request(url, data=body, method="POST", headers={"Content-Type": "application/json", "Authorization": f"Bearer {env('WHISK_SERVICE_TOKEN')}"})
    with urllib.request.urlopen(req, timeout=10) as resp:
        return json.loads(resp.read())

def _platform_url() -> str:
    """The app's own routes on the platform API, .../v1/orgs/<org>/apps/<app>, read from
    WHISK_QUEUE_URL, which is that address plus /events."""
    url = env("WHISK_QUEUE_URL")
    return url[: -len("/events")] if url.endswith("/events") else url

class PlatformError(Exception):
    """The platform's error for a call the app made with its service token: a stable code, a
    sentence, a fix and the details."""

    def __init__(self, status: int, code: str, message: str, fix: str, details: dict[str, Any] | None = None):
        super().__init__(message)
        self.status, self.code, self.message, self.fix = status, code, message, fix
        self.details = details or {}

def _platform_call(method: str, path: str, wait: float, body: Any = None) -> Any:
    """One request to the app's own routes with the service token, read per call since it
    rotates, within wait seconds; the decoded answer, or None for 204."""
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(_platform_url() + path, data=data, method=method, headers={"Content-Type": "application/json", "Authorization": f"Bearer {env('WHISK_SERVICE_TOKEN')}"})
    try:
        with urllib.request.urlopen(req, timeout=wait) as resp:
            raw = resp.read()
            return json.loads(raw) if raw else None
    except urllib.error.HTTPError as e:
        raw = e.read()
        try:
            err = json.loads(raw).get("error") or {}
        except ValueError:
            err = {}
        if not err.get("code"):
            raise RuntimeError(f"{method} {path}: {e.code} {raw[:500]!r}") from e
        raise PlatformError(e.code, err["code"], err.get("message", ""), err.get("fix", ""), err.get("details")) from e

class _Domains:
    """The app's own custom domains, managed with its service token, so the app can let the
    businesses it serves point a domain of theirs at it. Each
    domain is a dict: id, hostname, status (pending_dns, pending_certificate or active), records
    to show whoever runs the name's DNS until it is verified, and added_by ("app" for the ones
    the app added, "team" for the business's). Keep each domain's id beside the customer it
    belongs to and remove by that id. A PlatformError carries the platform's code:
    DOMAIN_UNVERIFIED (details["records"] and details["missing"] say what is not in place yet),
    DOMAIN_TAKEN, PLAN_LIMIT_DOMAINS, RATE_LIMITED."""

    def list(self) -> list[dict[str, Any]]:
        return _platform_call("GET", "/domains", 15)["items"]

    def add(self, hostname: str) -> dict[str, Any]:
        return _platform_call("POST", "/domains", 15, {"hostname": hostname})

    def verify(self, id: str) -> dict[str, Any]:
        """Check the records and have the certificate issued; it can take half a minute."""
        return _platform_call("POST", f"/domains/{urllib.parse.quote(id, safe='')}/verify", 60)

    def remove(self, id: str) -> None:
        _platform_call("DELETE", f"/domains/{urllib.parse.quote(id, safe='')}", 15)

domains = _Domains()

@dataclass(frozen=True)
class Delivery:
    """One webhook delivery, proven to be the platform's: the id to dedupe on, the source name
    from the manifest, when the platform received it, the provider's raw body and the provider's
    own headers (the x-whisk-webhook-orig- prefix removed)."""

    id: str
    source: str
    received_at: str
    body: bytes
    headers: Mapping[str, str]

RecordFn = Callable[[str, str, Any, bool], dict[str, Any]]

def _delivery_signature(key: bytes, id: str, received_at: str, body: bytes) -> str:
    """"v1=" + hex(HMAC-SHA256(key, id "\\n" received_at "\\n" body))."""
    return "v1=" + hmac.new(key, f"{id}\n{received_at}\n".encode() + body, hashlib.sha256).hexdigest()

class _Deliveries:
    """Wraps a webhook handler: reads the raw body, checks
    X-Whisk-Delivery-Signature under WHISK_DELIVERY_KEY in constant time, refuses an app-to-app
    call (X-Whisk-Service-App) or an unsigned request with 401 DELIVERY_UNVERIFIED, records the
    delivery with verified=True and dedupes on X-Whisk-Webhook-Id, and only then runs the app's
    function. A repeat (retry, replay) answers the recorded row without running it."""

    @staticmethod
    def verify(headers: Mapping[str, str], body: bytes) -> str:
        """"" when the request is a platform delivery, else why not: no_key, service_app, missing, mismatch."""
        h = {k.lower(): v for k, v in headers.items()}
        try:
            key = base64.b64decode(os.environ.get("WHISK_DELIVERY_KEY", ""), validate=True)
        except (binascii.Error, ValueError):
            key = b""
        id, received_at, sig = h.get("x-whisk-webhook-id", ""), h.get("x-whisk-webhook-received-at", ""), h.get("x-whisk-delivery-signature", "")
        if not key:
            return "no_key"
        if h.get("x-whisk-service-app"):
            return "service_app"
        if not id or not received_at or not sig.startswith("v1="):
            return "missing"
        expected = _delivery_signature(key, id, received_at, body)
        return "" if hmac.compare_digest(sig.encode("utf-8", "surrogateescape"), expected.encode()) else "mismatch"

    @staticmethod
    def handle(record: RecordFn) -> Callable[[Callable[[Delivery], Any]], Callable[[Request], Awaitable[Any]]]:
        """Decorator for a FastAPI webhook handler: `@app.post(path)` over `@deliveries.handle(record_event)`
        over `async def fn(delivery: Delivery)`. fn runs once per delivery id; an exception answers
        500 so the platform retries."""

        def wrap(fn: Callable[[Delivery], Any]) -> Callable[[Request], Awaitable[Any]]:
            async def handler(request: Request) -> Any:
                body = await request.body()
                why = _Deliveries.verify(request.headers, body)
                if why:
                    return JSONResponse({"error": {"code": "DELIVERY_UNVERIFIED", "message": f"This request is not a signed platform delivery ({why}).", "fix": "Only the platform delivers to a webhook handler, signing each delivery under WHISK_DELIVERY_KEY. Send the webhook through the source URL, not to the handler directly."}}, status_code=401)
                orig = {k.lower()[len("x-whisk-webhook-orig-"):]: v for k, v in request.headers.items() if k.lower().startswith("x-whisk-webhook-orig-")}
                delivery = Delivery(id=request.headers["x-whisk-webhook-id"], source=request.headers.get("x-whisk-webhook-source", ""), received_at=request.headers["x-whisk-webhook-received-at"], body=body, headers=orig)
                try:
                    payload = json.loads(body)
                except ValueError:
                    payload = {"raw": "not json"}
                rec = record(delivery.id, "webhook", {"source": delivery.source, "payload": payload}, True)
                if not rec["duplicate"]:
                    result = fn(delivery)
                    if inspect.isawaitable(result):
                        await result
                return rec

            handler.__name__ = getattr(fn, "__name__", "delivery_handler")
            return handler

        return wrap

deliveries = _Deliveries()
