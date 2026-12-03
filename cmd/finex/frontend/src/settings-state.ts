// The settings screen's pure logic: the texts around Start over.

/** The Start over confirm's question; backupDir is where the copy goes. */
export function startOverQuestion(backupDir: string): string {
  return `Start over? finex first copies everything to ${backupDir}\\finex-reset-<date and time>.db. Then accounts, categories, statements, pairs and export history are emptied.`;
}

/** The toast after Start over; path is the backup Go wrote. */
export function startedOver(path: string): string {
  return `Backed up to ${path}. finex is empty.`;
}
