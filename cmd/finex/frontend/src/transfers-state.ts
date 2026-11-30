// The Transfers screen's logic, without the DOM.
import type { MirrorRequest, PairRequest, PairView, TransferQuestion, TransferSide } from "./models.d.ts";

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

/** isOut is true for the side money leaves: the negative amount. */
export function isOut(s: TransferSide): boolean {
  return s.Amount.startsWith("-");
}

/**
 * unpairNote is the reason Unpair isn't offered, or "" when it is. A pair
 * doesn't say which side is the generated mirrored row, so a side counts only
 * when its wallet is in mirrored; Go re-checks every Unpair either way.
 */
export function unpairNote(p: PairView, mirrored: ReadonlySet<string> = new Set()): string {
  const refused = p.How === "mirror" && [p.Out, p.In].some((s) => s.Exported && mirrored.has(s.Wallet));
  return refused ? "The mirrored row is already in Spendee, so this can't be unpaired." : "";
}

/** Pick is a candidate's TxnID, the SendTo row, or nothing yet. */
export type Pick = number | "send" | null;

const NO_PICK = "Pick the row it pairs with.";

/**
 * answer turns a question and the user's pick into the request to send. A pick
 * that isn't one of the question's rows is the same error as no pick.
 */
export function answer(q: TransferQuestion, pick: Pick, remember: boolean, pattern: string):
  { pair: PairRequest } | { mirror: MirrorRequest } | { error: string } {
  if (pick === "send") {
    if (!q.SendTo.AccountID) return { error: NO_PICK };
    return { mirror: { TxnID: q.Row.TxnID, AccountID: q.SendTo.AccountID, Pattern: pattern } };
  }
  const other = q.Candidates.find((c) => c.TxnID === pick);
  if (!other) return { error: NO_PICK };
  const [out, inn] = isOut(q.Row) ? [q.Row, other] : [other, q.Row];
  return { pair: { OutID: out.TxnID, InID: inn.TxnID, RuleTxnID: remember ? q.Row.TxnID : 0, Pattern: remember ? pattern : "" } };
}
