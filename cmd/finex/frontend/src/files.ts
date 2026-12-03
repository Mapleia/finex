// The files screen: a drop zone and one card per file. Go keeps each preview;
// the page sends account picks and dates only.
import { upsertFile, canCommit, canRetry, commitLabel, statusText, needsInput, editsFromForm, commitText, headerAccount, accountLabel, readingLine } from "./files-state.ts";
import { sumLines, sumsTable } from "./sums.ts";
import { el } from "./dom.ts";
import { toast, toastError, errorText } from "./toast.ts";
import type { GoApp, On } from "./api.d.ts";
import type { FileView, StatementView } from "./models.d.ts";

let App: GoApp;
let list: FileView[] = [];
let cards: HTMLDivElement;
let progress: HTMLParagraphElement;
let batch: string[] = []; // readingLine's batch

export function mount(section: HTMLElement, app: GoApp, on: On) {
  App = app;
  const pick = el("button", { type: "button", text: "or pick files" });
  pick.addEventListener("click", () => App.PickFiles()); // views arrive as file:prepared
  const zone = el("div", { className: "dropzone" }, el("p", { text: "Drop statements here" }), pick);
  cards = el("div", { className: "file-cards" });
  progress = el("p", { className: "hint", role: "status", hidden: true });
  section.append(progress, zone, cards);
  on("file:prepared", (view) => {
    list = upsertFile(list, view);
    render();
  });
  on("file:notsaved", (msg) => toastError(msg));
}

export async function show() {
  const kept = (await App.PendingFiles()) ?? [];
  list = [...kept, ...list.filter((v) => !v.ID)]; // Go keeps every view that has an ID
  render();
}

function replace(old: FileView, view: FileView) {
  list = list.map((v) => (v === old ? view : v));
  render();
}

function render() {
  const r = readingLine(list, batch);
  batch = r.batch;
  progress.textContent = r.line;
  progress.hidden = !r.line;
  cards.replaceChildren(...list.map(card));
}

function card(view: FileView) {
  const error = el("p", { className: "error", role: "alert" });
  const fail = (err: unknown) => (error.textContent = errorText(err));
  const form = el("form", { className: "file-card" });
  form.addEventListener("submit", (e) => e.preventDefault());
  if (view.Status === "reading") { // Go refuses every action until it is read
    form.append(el("header", {}, el("strong", { className: "name", text: view.Name }), pill(view.Status)));
    return form;
  }

  const account = headerAccount(view); // shown once, in the header, when settled
  form.append(
    el("header", {},
      el("strong", { className: "name", text: view.Name }),
      el("span", { className: "parser", text: [view.Parser, account].filter(Boolean).join(" · ") }),
      pill(view.Status)),
  );
  if (view.Message) form.append(el("p", { className: "message", text: view.Message }));

  const editable = needsInput(view);
  // AlreadyKnown is per file: on the Rows line of a one-statement file, else on a line of its own.
  const stored = view.Status === "committed" ? commitText(view).stored : "";
  for (const s of view.Statements) form.append(statement(s, editable, view.Statements.length === 1 ? stored : "", !account));
  if (stored && view.Statements.length > 1) form.append(el("p", { className: "hint", text: stored }));
  if (editable) {
    form.addEventListener("change", async (e) => {
      // The form has no file inputs, so every value is a string.
      const edits = editsFromForm(view, Object.fromEntries(new FormData(form)) as Record<string, string>);
      try {
        replace(view, await App.EditFile(view.SHA, edits));
      } catch (err) {
        (e.target as HTMLElement).focus(); // the field just changed is the one to fix
        toastError(err);
      }
    });
  }

  const commit = el("button", { type: "button", className: "primary", text: commitLabel(view), disabled: !canCommit(view) });
  commit.addEventListener("click", async () => {
    commit.disabled = true;
    try {
      const done = await App.CommitFile(view.SHA);
      replace(view, done);
      const { ledger } = commitText(done);
      if (ledger) toast(ledger);
    } catch (err) {
      commit.disabled = false;
      fail(err);
    }
  });
  const retry = el("button", { type: "button", text: "Retry" });
  retry.addEventListener("click", async () => {
    retry.disabled = true;
    retry.textContent = "Retrying…";
    try {
      replace(view, await App.RetryFile(view.ID));
    } catch (err) {
      retry.disabled = false;
      retry.textContent = "Retry";
      toastError(err);
    }
  });
  const discard = el("button", { type: "button", text: view.ID ? "Discard" : "Dismiss" });
  discard.addEventListener("click", async () => {
    try {
      if (view.ID) await App.DiscardFile(view.ID);
      list = list.filter((v) => v !== view);
      render();
    } catch (err) {
      fail(err);
    }
  });
  form.append(el("div", { className: "actions" }, ...(view.SHA && view.Status !== "committed" ? [commit] : []), ...(canRetry(view) ? [retry] : []), discard), error);
  return form;
}

function pill(status: string) {
  const p = el("span", { className: "pill", text: statusText(status) });
  p.dataset.status = status;
  return p;
}

function statement(s: StatementView, editable: boolean, stored: string, showAccount: boolean) {
  const box = el("div", { className: "statement" });
  const i = s.Index;
  const cands = s.Candidates;

  if (editable && (cands.length > 1 || !s.AccountID)) {
    const select = el("select", { name: `account-${i}` }, el("option", { value: "", text: "Pick an account" }));
    for (const c of cands) select.append(el("option", { value: c.ID, text: c.Wallet, selected: c.ID === s.AccountID }));
    box.append(el("label", {}, `Account${s.Account ? ` (${s.Account})` : ""}: `, select));
    if (cands.length === 0) box.append(el("p", { className: "hint", text: "No account fits this statement. Add one on the Setup screen." }));
  } else if (showAccount) {
    box.append(el("p", { text: `Account: ${accountLabel(s)}` }));
  }

  if (editable && s.NeedsPeriod) {
    box.append(el("label", {}, "From ", el("input", { type: "date", name: `from-${i}`, value: s.From })),
      el("label", {}, " to ", el("input", { type: "date", name: `to-${i}`, value: s.To })));
  } else {
    box.append(el("p", { text: `Period: ${s.From || "?"} to ${s.To || "?"}` }));
  }

  box.append(el("p", { className: "hint", text:
    `Rows: ${s.Rows}${s.Opening ? "" : " · Opening: not printed"}${s.Closing ? "" : " · Closing: not printed"}${stored ? ` · ${stored}` : ""}` }));
  const lines = sumLines(s);
  if (lines.length) box.append(sumsTable(lines));
  const problems = s.Problems;
  if (problems.length) box.append(el("ul", { className: "problems" }, ...problems.map((p) => el("li", { text: p }))));
  if (s.Refused) box.append(el("p", { className: "refused", text: s.Refused }));
  return box;
}

