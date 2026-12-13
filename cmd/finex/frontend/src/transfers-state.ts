// The Transfers screen's logic, without the DOM.
import { toastError } from "./toast.ts";
import type { EditRowRequest, MirrorRequest, PairRequest, TransferCandidate, TransferSide, UnpairedTransfer, WalletChoice } from "./models.d.ts";

const HOW: Record<string, string> = {
  id: "By id",
  amount: "By amount",
  user: "Confirmed by you",
  mirror: "Mirrored",
};

/** howLabel is the words for how a pair was made; an unknown kind shows as it is. */
export function howLabel(how: string): string {
  return HOW[how] ?? how;
}

/** candidateMeta is a candidate's date and wallet, plus where its row was sent when pairing with it undoes that send. */
export function candidateMeta(c: TransferCandidate): string {
  return [c.Date, c.Wallet, ...(c.MirrorWallet ? [`Sent to ${c.MirrorWallet}`] : [])].join(" · ");
}

/** Pick is a candidate's TxnID, the SendTo row, or nothing yet. */
export type Pick = number | "send" | null;

const NO_PICK = "Pick the row it pairs with.";

/** Asked is what answer needs: a question, or an unpaired row, which has no SendTo. */
type Asked = { Row: TransferSide; Candidates: TransferCandidate[]; SendTo?: WalletChoice };

/**
 * answer turns a question (or an unpaired row) and the user's pick into the request to send. A pick
 * that isn't one of the question's rows is the same error as no pick. The side
 * of each row is Go's Out, never read from the amount text. Without remember
 * the pattern is not sent.
 */
export function answer(q: Asked, pick: Pick, remember: boolean, pattern: string):
  { pair: PairRequest } | { mirror: MirrorRequest } | { error: string } {
  if (pick === "send") {
    const to = q.SendTo?.AccountID;
    if (!to) return { error: NO_PICK };
    return { mirror: sendRequest(q.Row, to, remember, pattern) };
  }
  const other = q.Candidates.find((c) => c.TxnID === pick);
  if (!other) return { error: NO_PICK };
  const [out, inn] = q.Row.Out ? [q.Row, other] : [other, q.Row];
  return { pair: { OutID: out.TxnID, InID: inn.TxnID, RuleTxnID: remember ? q.Row.TxnID : 0, Pattern: remember ? pattern : "" } };
}

/** sendRequest sends row to a mirrored wallet; without remember the pattern is not sent. */
export function sendRequest(row: TransferSide, accountID: string, remember: boolean, pattern: string): MirrorRequest {
  return { TxnID: row.TxnID, AccountID: accountID, Remember: remember, Pattern: remember ? pattern : "" };
}

/** unpairedTitle is the section's heading with its count; null with none, when the section is absent. */
export function unpairedTitle(n: number): string | null {
  return n > 0 ? `Unpaired transfers (${n})` : null;
}

/** notTransferRequest leaves an unpaired row uncategorized and keeps its labels. */
export function notTransferRequest(u: UnpairedTransfer): EditRowRequest {
  return { ID: u.Row.TxnID, Category: "", Labels: [...u.Labels] };
}

/**
 * rememberByDefault is whether an offer's Remember box starts ticked: only when
 * the row has a description, since a blank pattern can't be saved as a rule.
 */
export function rememberByDefault(row: TransferSide): boolean {
  return row.Description.trim() !== "";
}

/**
 * runWrite calls a write, then reloads the view from Go. A failed write saved
 * nothing, but the view may be stale, so it reloads first and shows the error
 * after.
 */
export async function runWrite(
  write: () => Promise<void>,
  reload: () => Promise<void>,
  fail: (err: unknown) => void = toastError,
) {
  try {
    await write();
  } catch (err) {
    await reload();
    fail(err);
    return;
  }
  await reload();
}
