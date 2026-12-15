// The Transfers screen: Out and In side by side with How between them.
// Questions pick a row, offers send a row to a mirrored wallet, unpaired
// transfers pair with a candidate or stop being transfers, pairs can be unpaired. Text from Go goes in via textContent only.
import { confirmBox } from "./confirm.ts";
import { count } from "./count.ts";
import { el, headRow } from "./dom.ts";
import { tip } from "./tips.ts";
import { toast, toastError } from "./toast.ts";
import { answer, candidateMeta, howLabel, notTransferRequest, runWrite, sendRequest } from "./transfers-state.ts";
import type { Pick } from "./transfers-state.ts";
import type { GoApp } from "./api.d.ts";
import type { MirrorOffer, PairRuleView, PairView, TransferCandidate, TransferQuestion, TransfersView, TransferSide, UnpairedTransfer } from "./models.d.ts";

let app: GoApp, groups: HTMLDivElement, counts: HTMLParagraphElement, rules: HTMLDetailsElement;

// run calls a write, then reloads the view; a failed write reloads before its error shows.
const run = (write: () => Promise<void>) => runWrite(write, show);

const empty = (text: string) => el("p", { className: "empty-line", text });
const tag = (className: string, text: string) => el("span", { className: `tf-gutter pill ${className}`, text });

// column marks an element as the Out or In column; the narrow layout shows the label.
function column(node: HTMLElement, out: boolean) {
  node.classList.add(out ? "out" : "in");
  node.dataset.side = out ? "Out" : "In";
  return node;
}

// side is one row in its column: Out for the side money leaves, else In. It
// reads date and wallet over the description, with the amount on the right.
function side(s: TransferSide) {
  const where = [s.Date, s.Wallet, ...(s.Exported ? ["Exported"] : []), ...(s.Held ? ["Saved export"] : [])].join(" · ");
  return column(el("div", { className: "tf-side" },
    el("span", { className: "tf-meta hint small", text: where }), el("span", { className: "tf-desc", text: s.Description }),
    el("span", { className: "num", text: s.Amount })), s.Out);
}

// line puts row, the gutter and other in Out, How, In order; other fills the
// column opposite row.
function line(row: TransferSide, gutter: HTMLElement, other: HTMLElement) {
  column(other, !row.Out);
  return el("div", { className: "tf-line" }, ...(row.Out ? [side(row), gutter, other] : [other, gutter, side(row)]));
}

function group(title: string, hint: string, ...body: Node[]) {
  return el("div", { className: "tf-group" },
    el("h2", {}, el("span", { text: title }), el("span", { className: "hint", text: hint })), ...body);
}

// tipGroup is a group whose explanation is a tip: a note under the heading, then a (?) in it.
// makeTip builds the tip for the heading, so each tip's ID stays a literal the Go test can read.
function tipGroup(title: string, makeTip: (h2: HTMLElement) => HTMLElement, ...body: Node[]) {
  const h2 = el("h2", {}, el("span", { text: title }));
  return el("div", { className: "tf-group" }, el("div", { className: "tf-head" }, h2, makeTip(h2)), ...body);
}

// pickRow is a radio row for one candidate or the Send choice.
function pickRow(name: string, meta: string, desc: string, amount: string, onPick: () => void) {
  const input = el("input", { type: "radio", name });
  input.addEventListener("change", onPick);
  return el("label", { className: "tf-side tf-pick" }, input,
    el("span", { className: "tf-meta hint small", text: meta }), el("span", { className: "tf-desc", text: desc }),
    el("span", { className: "num", text: amount }));
}

// candidateStack is the radio group of a row's candidates, plus any extra choices after them.
function candidateStack(name: string, row: TransferSide, candidates: TransferCandidate[], onPick: (id: number) => void, ...extra: HTMLElement[]) {
  return el("div", { className: "tf-stack", role: "radiogroup", "aria-label": `Other side of ${row.Description}` },
    ...candidates.map((c) => pickRow(name, candidateMeta(c), c.Description, c.Amount, () => onPick(c.TxnID))), ...extra);
}

function question(q: TransferQuestion) {
  let pick: Pick = null;
  const name = `tf-q-${q.Row.TxnID}`;
  const stack = candidateStack(name, q.Row, q.Candidates, (id) => { pick = id; },
    ...(q.SendTo.AccountID ? [pickRow(name, "Mirrored wallet", `Send to ${q.SendTo.Wallet}`, "", () => { pick = "send"; })] : []));
  const remember = el("input", { type: "checkbox", checked: true });
  const pattern = el("input", { type: "text", value: q.Row.Description });
  pattern.setAttribute("aria-label", "Description contains");
  const pairBtn = el("button", { type: "button", className: "primary", text: "Pair" });
  pairBtn.addEventListener("click", () => {
    const a = answer(q, pick, remember.checked, pattern.value);
    if ("error" in a) toast(a.error, { error: true });
    else if ("pair" in a) run(() => app.ConfirmPair(a.pair));
    else run(() => app.MirrorTo(a.mirror));
  });
  const none = el("button", { type: "button", text: "None of these" });
  none.addEventListener("click", () => run(() => app.NoneOfThese(q.Row.TxnID)));
  return el("div", { className: "tf-question" },
    line(q.Row, tag("tag-question", count(q.Candidates.length, "candidate", "candidates")), stack),
    ...(q.Note ? [el("p", { className: "hint small", text: q.Note })] : []),
    el("div", { className: "tf-foot" },
      el("div", { className: "tf-remember" },
        el("label", { className: "check" }, remember, " Remember:"), pattern,
        el("span", {}, "in ", el("span", { className: "tf-wallet", text: q.Row.Wallet }), " goes to the wallet I pair it with")),
      el("span", { className: "buttons" }, none, pairBtn)));
}

// offer is a row with a dashed slot for the Send form. Ticked, Remember saves
// the pattern as a rule; it starts ticked only when the row has a description.
function offer(o: MirrorOffer) {
  const id = `tf-o-${o.Row.TxnID}`;
  const select = el("select", { id: `${id}-w` }, ...o.Wallets.map((w) => el("option", { value: w.AccountID, text: w.Wallet })));
  const remember = el("input", { type: "checkbox", checked: o.Row.Description.trim() !== "" });
  const pattern = el("input", { type: "text", id: `${id}-p`, value: o.Row.Description });
  const send = el("button", { type: "button", text: "Send" });
  send.addEventListener("click", () =>
    run(() => app.MirrorTo(sendRequest(o.Row, select.value, remember.checked, pattern.value))));
  const slot = el("div", { className: "tf-slot" },
    el("div", { className: "tf-slot-form" },
      el("label", { htmlFor: select.id, text: "Send to" }), select,
      el("label", { htmlFor: pattern.id, text: "Contains" }), pattern,
      el("label", { className: "check" }, remember, " Remember as a rule"), send),
    el("p", { className: "hint small", text: `Ticked, Remember saves a rule for ${o.Row.Wallet} rows that contain this text.` }));
  return line(o.Row, tag("tag-send", "Send"), slot);
}

const NO_CANDIDATE = "No matching row in another wallet. Import the other side, or mark it not a transfer.";

// unpairedLine is a Transfer row with no other side. Its foot offers Not a
// transfer, and Pair with… (a panel of Go's candidates) only when Go found some.
function unpairedLine(u: UnpairedTransfer) {
  const notBtn = el("button", { type: "button", text: "Not a transfer", "aria-label": `${u.Row.Description} is not a transfer` });
  notBtn.addEventListener("click", () => run(() => app.EditRow(notTransferRequest(u))));
  const buttons = el("span", { className: "buttons" }, notBtn);
  const extra: HTMLElement[] = [];
  if (u.Candidates.length > 0) {
    let pick: Pick = null;
    const name = `tf-u-${u.Row.TxnID}`;
    const stack = candidateStack(name, u.Row, u.Candidates, (id) => { pick = id; });
    const pairBtn = el("button", { type: "button", className: "primary", text: "Pair" });
    pairBtn.addEventListener("click", () => {
      const a = answer(u, pick, false, "");
      if ("pair" in a) run(() => app.ConfirmPair(a.pair));
      else if ("error" in a) toast(a.error, { error: true });
    });
    const panel = el("div", { className: "tf-confirm", hidden: true }, stack, el("div", { className: "buttons" }, pairBtn));
    const open = el("button", { type: "button", text: "Pair with…", "aria-expanded": "false" });
    open.addEventListener("click", () => {
      panel.hidden = !panel.hidden;
      open.setAttribute("aria-expanded", String(!panel.hidden));
    });
    buttons.append(open);
    extra.push(panel);
  }
  const note = u.Candidates.length > 0 ? count(u.Candidates.length, "possible match", "possible matches") : NO_CANDIDATE;
  return el("div", { className: "tf-question" },
    line(u.Row, tag("tag-unpaired", "Unpaired"), el("span", { className: "hint small", text: note })),
    el("div", { className: "tf-foot" }, el("span"), buttons), ...extra);
}

// pairLine is one pair with Unpair behind a confirm row, or Go's reason it
// can't be unpaired in its place.
function pairLine(p: PairView) {
  let act: HTMLElement;
  const extra: HTMLElement[] = [];
  if (p.Refusal) {
    act = el("span", { className: "tf-act tf-refused small", text: p.Refusal });
  } else {
    const open = el("button", { type: "button", text: "Unpair", "aria-label": `Unpair ${p.Out.Description}` });
    const effect = p.How === "mirror"
      ? "The mirrored row is deleted and the other row goes back to unpaired."
      : "Both rows go back to unpaired.";
    const confirm = confirmBox({
      label: `Unpair ${p.Out.Description}`, opener: open, action: "Unpair",
      body: [el("p", {}, el("strong", { text: `Unpair ${p.Out.Description} and ${p.In.Description}?` })),
        el("p", { className: "hint small", text: `${effect} Rows already exported are not changed.` })],
      onConfirm: () => run(() => app.Unpair(p.ID)),
    });
    confirm.box.classList.add("tf-confirm");
    open.addEventListener("click", confirm.open);
    act = el("span", { className: "tf-act" }, open);
    extra.push(confirm.box);
  }
  return [el("div", { className: "tf-line" }, side(p.Out), tag("tag-how", howLabel(p.How)), side(p.In), act), ...extra];
}

function ruleRow(r: PairRuleView) {
  const remove = el("button", { type: "button", text: "Remove", "aria-label": `Remove rule ${r.Pattern}` });
  remove.addEventListener("click", () => run(() => app.RemovePairRule(r.ID)));
  return el("tr", {},
    el("td", { text: r.Wallet }), el("td", { text: r.Pattern }),
    el("td", { text: r.OtherWallet }), el("td", {}, remove));
}

function render(v: TransfersView) {
  const hasMirror = v.Offers.length > 0 || v.Questions.some((q) => q.SendTo.AccountID);
  counts.textContent = [count(v.Questions.length, "question", "questions"),
    `${v.Offers.length} waiting for the other side`, `${v.Pairs.length} paired`].join(" · ");
  groups.replaceChildren(
    tipGroup("Questions", (h2) => tip("transfers-questions", "Questions", "Pick the row each one pairs with.", h2),
      ...(v.Questions.length ? v.Questions.map(question) : [empty("No transfers to confirm.")])),
    ...(hasMirror ? [group("Waiting for the other side", "Send to a mirrored wallet; only wallets in the row's currency",
      ...(v.Offers.length ? v.Offers.map(offer) : [empty("Nothing is waiting for its other side.")]))] : []),
    ...(v.Unpaired.length > 0 ? [tipGroup(`Unpaired transfers (${v.Unpaired.length})`,
      (h2) => tip("transfers-unpaired", "Unpaired transfers", "Marked as transfers, with no other side yet.", h2),
      ...v.Unpaired.map(unpairedLine))] : []),
    group("Paired", "Pairs with at least one side not yet exported",
      ...(v.Pairs.length ? v.Pairs.flatMap(pairLine) : [empty("No pairs waiting for export.")])));
  rules.replaceChildren(el("summary", { text: `Pair rules (${v.Rules.length})` }),
    v.Rules.length === 0 ? empty("No pair rules yet.") : el("table", {},
      headRow(["Wallet", "Description contains", "Goes to", ""]),
      el("tbody", {}, ...v.Rules.map(ruleRow))));
}

export function mount(section: HTMLElement, goApp: GoApp) {
  app = goApp;
  counts = el("p", { className: "tf-counts hint" });
  groups = el("div");
  rules = el("details", { className: "tf-rules group" });
  const cols = el("div", { className: "tf-cols" }, ...["Out", "How", "In", ""].map((t) => el("span", { text: t })));
  cols.setAttribute("aria-hidden", "true");
  section.append(el("h1", { text: "Transfers" }), counts, cols, groups, rules);
}

export async function show() {
  try {
    render(await app.Transfers());
  } catch (err) {
    toastError(err);
  }
}
