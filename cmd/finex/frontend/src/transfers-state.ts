// The Transfers screen's logic, without the DOM.
import { toastError, toastWarning } from "./toast.ts";
import type { MirrorRequest, PairRequest, TransferCandidate, TransferQuestion, TransferSide, WriteResult } from "./models.d.ts";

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

/**
 * answer turns a question and the user's pick into the request to send. A pick
 * that isn't one of the question's rows is the same error as no pick. The side
 * of each row is Go's Out, never read from the amount text. Without remember
 * the pattern is not sent.
 */
export function answer(q: TransferQuestion, pick: Pick, remember: boolean, pattern: string):
  { pair: PairRequest } | { mirror: MirrorRequest } | { error: string } {
  if (pick === "send") {
    if (!q.SendTo.AccountID) return { error: NO_PICK };
    return { mirror: sendRequest(q.Row, q.SendTo.AccountID, remember, pattern) };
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

/**
 * rememberByDefault is whether an offer's Remember box starts ticked: only when
 * the row has a description, since a blank pattern can't be saved as a rule.
 */
export function rememberByDefault(row: TransferSide): boolean {
  return row.Description.trim() !== "";
}

/** How runWrite tells the user: a saved write's Warning, or an error. */
export interface Notify {
  warning(res: WriteResult): void;
  error(err: unknown): void;
}

/**
 * runWrite calls a write, then reloads the view from Go. A failed write may
 * mean the view is stale, so it reloads first and shows the error after. A
 * Warning means the write is saved and a step after it failed.
 */
export async function runWrite(
  write: () => Promise<WriteResult>,
  reload: () => Promise<void>,
  notify: Notify = { warning: toastWarning, error: toastError },
) {
  try {
    notify.warning(await write());
  } catch (err) {
    await reload();
    notify.error(err);
    return;
  }
  await reload();
}
