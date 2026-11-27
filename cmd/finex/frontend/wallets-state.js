// Page logic for the wallets screen, kept free of the DOM so node --test can run it.

// blockersByStatement gives one entry per statement with its reasons in
// order, so a statement that is both a problem and a chain break shows once.
export function blockersByStatement(w) {
  const byID = new Map();
  for (const b of w.Blockers ?? []) {
    if (!byID.has(b.StatementID)) byID.set(b.StatementID, { StatementID: b.StatementID, Reasons: [] });
    byID.get(b.StatementID).Reasons.push(b.Reason);
  }
  return [...byID.values()];
}

export function walletState(w) {
  if ((w.Blockers ?? []).length > 0) return "red";
  if (w.Uncategorized > 0) return "uncategorized";
  if (w.Unexported === 0) return "nothing new";
  return "ready";
}

const STATE_LABELS = {
  red: "Doesn't add up",
  ready: "Ready",
  uncategorized: "Uncategorized",
  "nothing new": "Nothing new",
};

// stateLabel is the plain label for a walletState value.
export const stateLabel = (state) => STATE_LABELS[state];

export const canExport = (w) => walletState(w) === "ready";

export const canAccept = (note) => (note ?? "").trim() !== "";

// exportSteps is what to do in Spendee with the built file, in order.
export function exportSteps(view) {
  const steps = [
    `In Spendee, import a file and upload "${view.Name}".`,
    `Pick the wallet "${view.Wallet}".`,
    `Leave "Include first row" unticked: it is the header.`,
    ...(view.Mapping ?? []),
  ];
  if ((view.NewCategories ?? []).length > 0) {
    steps.push(`For the new categories, choose "Create a new Category".`);
  }
  steps.push(`Finish the import, then come back and click "I imported it into Spendee".`);
  return steps;
}
