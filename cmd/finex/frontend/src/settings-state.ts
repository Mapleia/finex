// The settings screen's pure logic: the texts around Start over.

/** The Start over confirm's question; backupDir is where the copy goes. */
export function startOverQuestion(backupDir: string): string {
  return `Start over? finex first copies everything to ${backupDir}\\finex-reset-<date and time>.db. Then accounts, categories, statements, pairs and export history are emptied.`;
}

/** The toast after Start over; path is the backup Go wrote. */
export function startedOver(path: string): string {
  return `Backed up to ${path}. finex is empty.`;
}

/** The Reset export history confirm: the question, then what happens; backupDir is where the copy goes. */
export function resetExportsText(backupDir: string): { question: string; effects: string[] } {
  return {
    question: "Reset export history? finex forgets that any row was exported.",
    effects: [
      "The next import file of every wallet starts from its first row, with a fresh starting amount.",
      "Exported rows become editable again: categories, pairs and mirrors.",
      "Any saved export that isn't confirmed is dropped.",
      `A backup of everything is kept at ${backupDir}\\finex-before-export-reset-<date and time>.db.`,
    ],
  };
}

/** The toast after Reset export history; path is the backup Go wrote. */
export function exportsReset(path: string): string {
  return `Export history reset. Backed up to ${path}.`;
}
