// The Transfers screen: Out and In side by side with How between them.
// Questions pick a row, offers send a row to a mirrored wallet, pairs can be
// unpaired. Text from Go goes in via textContent only.
import { count } from "./count.ts";
import { el } from "./dom.ts";
import { toast, toastError } from "./toast.ts";
import { answer, howLabel, isOut, unpairNote } from "./transfers-state.ts";
import type { Pick } from "./transfers-state.ts";
import type { GoApp } from "./api.d.ts";
import type { MirrorOffer, PairRuleView, PairView, TransferQuestion, TransfersView, TransferSide, WriteResult } from "./models.d.ts";

let app: GoApp, groups: HTMLDivElement, counts: HTMLParagraphElement, rules: HTMLDetailsElement;

// run calls a write, toasts its error or Warning (the write is saved) and reloads.
async function run(write: () => Promise<WriteResult>) {
  try {
    const res = await write();
    if (res.Warning) toast(res.Warning, { error: true });
  } catch (err) {
    toastError(err);
    return;
  }
  await show();
}

const text = (tag: "span" | "p", className: string, content: string) => el(tag, { className, textContent: content });
const empty = (content: string) => text("p", "tf-empty", content);
const tag = (className: string, content: string) => text("span", `tf-gutter pill ${className}`, content);

// column marks an element as the Out or In column; the narrow layout shows the label.
function column(node: HTMLElement, out: boolean) {
  node.classList.add(out ? "out" : "in");
  node.dataset.side = out ? "Out" : "In";
  return node;
}

// side is one row in its column: Out for the negative amount, else In. It reads
// date and wallet over the description, with the amount on the right.
function side(s: TransferSide) {
  const where = [s.Date, s.Wallet, ...(s.Exported ? ["In Spendee"] : [])].join(" · ");
  return column(el("div", { className: "tf-side" },
    text("span", "tf-meta", where), text("span", "tf-desc", s.Description), text("span", "num", s.Amount)), isOut(s));
}

// line puts row, the gutter and other in Out, How, In order; other fills the
// column opposite row.
function line(row: TransferSide, gutter: HTMLElement, other: HTMLElement) {
  const out = isOut(row);
  column(other, !out);
  return el("div", { className: "tf-line" }, ...(out ? [side(row), gutter, other] : [other, gutter, side(row)]));
}

function group(title: string, hint: string, ...body: Node[]) {
  return el("div", { className: "tf-group" },
    el("h2", {}, text("span", "", title), text("span", "tf-muted", hint)), ...body);
}

// pickRow is a radio row for one candidate or the Send choice.
function pickRow(name: string, meta: string, desc: string, amount: string, onPick: () => void) {
  const input = el("input", { type: "radio", name });
  input.addEventListener("change", onPick);
  return el("label", { className: "tf-side tf-pick" }, input,
    text("span", "tf-meta", meta), text("span", "tf-desc", desc), text("span", "num", amount));
}

function question(q: TransferQuestion) {
  let pick: Pick = null;
  const name = `tf-q-${q.Row.TxnID}`;
  const rows = q.Candidates.map((c) =>
    pickRow(name, [c.Date, c.Wallet].join(" · "), c.Description, c.Amount, () => { pick = c.TxnID; }));
  if (q.SendTo.AccountID) {
    rows.push(pickRow(name, "Mirrored wallet", `Send to ${q.SendTo.Wallet}`, "", () => { pick = "send"; }));
  }
  const stack = el("div", { className: "tf-stack", role: "radiogroup" }, ...rows);
  stack.setAttribute("aria-label", `Other side of ${q.Row.Description}`);
  const remember = el("input", { type: "checkbox", checked: true });
  const pattern = el("input", { type: "text", value: q.Row.Description });
  pattern.setAttribute("aria-label", "Description contains");
  const pairBtn = el("button", { type: "button", className: "primary", textContent: "Pair" });
  pairBtn.addEventListener("click", () => {
    const a = answer(q, pick, remember.checked, pattern.value);
    if ("error" in a) toast(a.error, { error: true });
    else if ("pair" in a) run(() => app.ConfirmPair(a.pair));
    else run(() => app.MirrorTo(a.mirror));
  });
  const none = el("button", { type: "button", textContent: "None of these" });
  none.addEventListener("click", () => run(() => app.NoneOfThese(q.Row.TxnID)));
  return el("div", { className: "tf-question" },
    line(q.Row, tag("tag-question", count(q.Candidates.length, "candidate", "candidates")), stack),
    ...(q.Note ? [text("p", "tf-muted tf-small", q.Note)] : []),
    el("div", { className: "tf-foot" },
      el("div", { className: "tf-remember" },
        el("label", { className: "tf-check" }, remember, " Remember:"), pattern,
        el("span", {}, "in ", text("span", "tf-wallet", q.Row.Wallet), " goes to the wallet I pair it with")),
      el("span", { className: "tf-buttons" }, none, pairBtn)));
}

// offer is a row with a dashed slot for the Send form.
function offer(o: MirrorOffer) {
  const id = `tf-o-${o.Row.TxnID}`;
  const select = el("select", { id: `${id}-w` }, ...o.Wallets.map((w) => el("option", { value: w.AccountID, textContent: w.Wallet })));
  const pattern = el("input", { type: "text", id: `${id}-p`, value: o.Row.Description });
  const send = el("button", { type: "button", textContent: "Send" });
  send.addEventListener("click", () => run(() => app.MirrorTo({ TxnID: o.Row.TxnID, AccountID: select.value, Pattern: pattern.value })));
  const slot = el("div", { className: "tf-slot" },
    el("div", { className: "tf-slot-form" },
      el("label", { htmlFor: select.id, textContent: "Send to" }), select,
      el("label", { htmlFor: pattern.id, textContent: "Contains" }), pattern, send),
    text("p", "tf-muted tf-small", `Your choice is remembered as a rule for ${o.Row.Wallet} rows that contain this text.`));
  return line(o.Row, tag("tag-send", "Send"), slot);
}

// pairLine is one pair with Unpair behind a confirm row, or the reason it
// can't be unpaired in its place.
function pairLine(p: PairView, mirrored: ReadonlySet<string>) {
  const note = unpairNote(p, mirrored);
  const confirm = el("div", { className: "tf-confirm", hidden: true });
  let act: HTMLElement;
  if (note) {
    act = text("span", "tf-act tf-refused", note);
  } else {
    const open = el("button", { type: "button", textContent: "Unpair" });
    open.setAttribute("aria-label", `Unpair ${p.Out.Description}`);
    open.setAttribute("aria-expanded", "false");
    const cancel = el("button", { type: "button", textContent: "Cancel" });
    open.addEventListener("click", () => {
      confirm.hidden = !confirm.hidden;
      open.setAttribute("aria-expanded", String(!confirm.hidden));
      if (!confirm.hidden) cancel.focus();
    });
    cancel.addEventListener("click", () => {
      confirm.hidden = true;
      open.setAttribute("aria-expanded", "false");
      open.focus();
    });
    const go = el("button", { type: "button", className: "primary", textContent: "Unpair" });
    go.addEventListener("click", () => run(() => app.Unpair(p.ID)));
    const effect = p.How === "mirror"
      ? "The mirrored row is deleted and the other row goes back to unpaired."
      : "Both rows go back to unpaired.";
    confirm.append(
      el("p", {}, el("strong", { textContent: `Unpair ${p.Out.Description} and ${p.In.Description}?` })),
      text("p", "tf-muted tf-small", `${effect} Rows already in a Spendee export are not changed.`),
      el("div", { className: "tf-buttons" }, go, cancel));
    act = el("span", { className: "tf-act" }, open);
  }
  return [el("div", { className: "tf-line" }, side(p.Out), tag("tag-how", howLabel(p.How)), side(p.In), act), confirm];
}

function ruleRow(r: PairRuleView) {
  const remove = el("button", { type: "button", textContent: "Remove" });
  remove.setAttribute("aria-label", `Remove rule ${r.Pattern}`);
  remove.addEventListener("click", () => run(() => app.RemovePairRule(r.ID)));
  return el("tr", {},
    el("td", { textContent: r.Wallet }), el("td", { textContent: r.Pattern }),
    el("td", { textContent: r.OtherWallet }), el("td", {}, remove));
}

function render(v: TransfersView) {
  // A pair doesn't say which side is the mirrored row, so unpairNote learns the
  // mirrored wallets' names from what else the view mentions.
  const mirrored = new Set([
    ...v.Offers.flatMap((o) => o.Wallets.map((w) => w.Wallet)),
    ...v.Questions.filter((q) => q.SendTo.AccountID).map((q) => q.SendTo.Wallet),
    ...v.Rules.map((r) => r.OtherWallet),
  ]);
  const hasMirror = v.Offers.length > 0 || v.Questions.some((q) => q.SendTo.AccountID);
  counts.textContent = [count(v.Questions.length, "question", "questions"),
    `${v.Offers.length} waiting for the other side`, `${v.Pairs.length} paired`].join(" · ");
  groups.replaceChildren(
    group("Questions", "Pick the row each one pairs with",
      ...(v.Questions.length ? v.Questions.map(question) : [empty("No transfers to confirm.")])),
    ...(hasMirror ? [group("Waiting for the other side", "Send to a mirrored wallet; only wallets in the row's currency",
      ...(v.Offers.length ? v.Offers.map(offer) : [empty("Nothing is waiting for its other side.")]))] : []),
    group("Paired", "Pairs with at least one side not yet in Spendee",
      ...(v.Pairs.length ? v.Pairs.flatMap((p) => pairLine(p, mirrored)) : [empty("No pairs waiting for export.")])));
  rules.replaceChildren(el("summary", { textContent: `Pair rules (${v.Rules.length})` }),
    v.Rules.length === 0 ? empty("No pair rules yet.") : el("table", {},
      el("thead", {}, el("tr", {}, ...["Wallet", "Description contains", "Goes to", ""].map((t) => el("th", { textContent: t })))),
      el("tbody", {}, ...v.Rules.map(ruleRow))));
}

export function mount(section: HTMLElement, goApp: GoApp) {
  app = goApp;
  counts = el("p", { className: "tf-counts" });
  groups = el("div");
  rules = el("details", { className: "tf-rules" });
  const cols = el("div", { className: "tf-cols" }, ...["Out", "How", "In", ""].map((t) => el("span", { textContent: t })));
  cols.setAttribute("aria-hidden", "true");
  section.append(el("h1", { textContent: "Transfers" }), counts, cols, groups, rules);
}

export async function show() {
  try {
    render(await app.Transfers());
  } catch (err) {
    toastError(err);
  }
}
