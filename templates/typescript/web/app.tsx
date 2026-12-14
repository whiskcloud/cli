import { createResource, createSignal, For, Show } from "solid-js";
import { render } from "solid-js/web";

type Me = { appName: string; name: string; signedIn: boolean };
type Note = { id: number; body: string; authorEmail: string };

const me = (): Me => JSON.parse(document.getElementById("whisk-me")?.textContent ?? "{}") as Me;

const json = async <T,>(res: Response): Promise<T> => {
  if (!res.ok) throw new Error(((await res.json().catch(() => ({}))) as { error?: string }).error ?? res.statusText);
  return (await res.json()) as T;
};

const listNotes = () => fetch("/notes", { signal: AbortSignal.timeout(10_000) }).then((r) => json<Note[]>(r));

const addNote = (body: string) =>
  fetch("/notes", { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ body }), signal: AbortSignal.timeout(10_000) }).then((r) => json<Note>(r));

const deleteNote = (id: number) =>
  fetch(`/notes/${id}`, { method: "DELETE", signal: AbortSignal.timeout(10_000) }).then((r) => (r.ok ? undefined : json<never>(r)));

const Notes = () => {
  const [notes, { refetch }] = createResource(listNotes);
  const [draft, setDraft] = createSignal("");
  const [error, setError] = createSignal("");
  const run = (work: Promise<unknown>) => work.then(() => (setError(""), refetch())).catch((e: Error) => setError(e.message));
  const submit = (e: SubmitEvent) => {
    e.preventDefault();
    run(addNote(draft()).then(() => setDraft("")));
  };
  return (
    <section>
      <h2>Notes</h2>
      <form onSubmit={submit}>
        <input value={draft()} onInput={(e) => setDraft(e.currentTarget.value)} placeholder="A note" aria-label="Note" />
        <button type="submit" disabled={!draft().trim()}>Add</button>
      </form>
      <Show when={error()}>{(message) => <p role="alert">{message()}</p>}</Show>
      <Show when={!notes.error} fallback={<p role="alert">Notes did not load. <button onClick={refetch}>Try again</button></p>}>
        <Show when={notes()} fallback={<p>Loading…</p>}>
          {(list) => (
            <Show when={list().length} fallback={<p>No notes yet.</p>}>
              <ul>
                <For each={list()}>
                  {(note) => (
                    <li>
                      {note.body} <button onClick={() => run(deleteNote(note.id))} aria-label={`Delete ${note.body}`}>Delete</button>
                    </li>
                  )}
                </For>
              </ul>
            </Show>
          )}
        </Show>
      </Show>
    </section>
  );
};

const App = (props: { me: Me }) => (
  <main style={{ "font-family": "system-ui", "max-width": "40rem", margin: "4rem auto", padding: "0 1rem" }}>
    <h1>{props.me.appName}</h1>
    <p>{props.me.signedIn ? `Signed in as ${props.me.name}.` : "You are not signed in."}</p>
    <p>
      <a href="/.whisk/login?return=/">Sign in</a> · <a href="/.whisk/logout?return=/">Sign out</a>
    </p>
    <Show when={props.me.signedIn}>
      <Notes />
    </Show>
  </main>
);

const root = document.getElementById("app");
if (root) render(() => <App me={me()} />, root);
