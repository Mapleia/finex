// What Wails gives the page, written by hand from cmd/finex/*.go: the bound
// App methods (window.go.main.App) and the runtime functions the page uses.
// A Go error rejects the call's promise with an Error holding its text, and
// Wails drops any value returned with it. A write that fails stores nothing,
// so after its error the page reloads what it shows.
import type {
  AccountForm, AccountView, ApplyRequest, ApplyView, BootState, CategoryEdit, EditRowRequest, ExportSettingsView, ExportView, FileView, FolderLook, FolderView, LabelChange,
  DismissalView, UsageRow, UsageView, MatchView, MirrorRequest, PairRequest, RuleView, SetupOptions, SuggestionView, StartOverResult, StatementDetail, StatementEdit, RemovedFile,
  TransfersView, WalletDetailView, WalletView,
} from "./models.d.ts";

/** The bound methods of cmd/finex's App. */
export interface GoApp {
  Boot(): Promise<BootState>;
  SetDebugLog(on: boolean): Promise<void>;
  SetHideCommitted(on: boolean): Promise<void>;
  OpenLogs(): Promise<void>;
  DataFolder(): Promise<string>;
  OpenDataFolder(): Promise<void>;
  BackupDir(): Promise<string>;
  StartOver(): Promise<StartOverResult>;
  StatementFolder(): Promise<FolderView>;
  /** ChooseStatementFolder opens a folder dialog; cancelling it resolves to the folder as it was. */
  ChooseStatementFolder(): Promise<FolderView>;
  StopStatementFolder(): Promise<FolderView>;
  SetFolderCommit(on: boolean): Promise<void>;
  ExportSettings(): Promise<ExportSettingsView>;
  SetExportFormat(id: string): Promise<void>;
  /** ResetExports resolves to the path of the backup it took first. */
  ResetExports(): Promise<string>;
  DismissedTips(): Promise<string[]>;
  /** DismissTip is refused for an ID Go has no tip for. */
  DismissTip(id: string): Promise<void>;
  ResetTips(): Promise<void>;

  Queue(): Promise<MatchView[]>;
  Search(text: string, mode: string, op: string, amount: string, to: string): Promise<MatchView[]>;
  Apply(r: ApplyRequest): Promise<ApplyView>;
  Rules(): Promise<RuleView[]>;
  RemoveRule(id: number): Promise<void>;
  AddCategory(name: string): Promise<void>;
  Suggestions(): Promise<SuggestionView[]>;
  Dismissed(): Promise<DismissalView[]>;
  DismissSuggestion(pattern: string, category: string): Promise<void>;
  RestoreSuggestion(pattern: string, category: string): Promise<void>;
  RemoveRedundant(ruleID: number, ids: number[]): Promise<void>;
  LabelUsage(): Promise<UsageView[]>;
  CategoryUsage(): Promise<UsageView[]>;
  RowsWith(kind: string, name: string): Promise<UsageRow[]>;
  RemoveLabel(name: string): Promise<LabelChange>;

  PickFiles(): Promise<FileView[]>;
  EditFile(sha: string, edits: StatementEdit[]): Promise<FileView>;
  CommitFile(sha: string): Promise<FileView>;
  DiscardFile(id: string): Promise<void>;
  RetryFile(id: string): Promise<FileView>;
  PendingFiles(): Promise<FileView[]>;
  /** OpenListed takes a FileView.ID whose CanOpen is set. A zip is shown selected in Explorer. */
  OpenListed(id: string): Promise<void>;
  /** OpenStored takes a StatementBlock.FileSHA whose CanOpen is set. */
  OpenStored(sha: string): Promise<void>;

  SetupOptions(): Promise<SetupOptions>;
  Accounts(): Promise<AccountView[]>;
  SaveAccount(f: AccountForm): Promise<AccountView>;
  AccountDraft(fileID: string, index: number): Promise<AccountForm>;
  RemoveAccount(id: string): Promise<void>;
  Categories(): Promise<string[]>;
  SaveCategories(edits: CategoryEdit[]): Promise<string>;

  Wallets(): Promise<WalletView[]>;
  /** RemoveFile takes a StatementBlock.FileSHA. */
  RemoveFile(sha: string): Promise<RemovedFile>;
  WalletDetail(accountID: string): Promise<WalletDetailView>;
  EditRow(r: EditRowRequest): Promise<void>;
  StatementDetail(accountID: string, id: number): Promise<StatementDetail>;
  AcceptStatement(accountID: string, id: number, note: string): Promise<void>;
  MarkFirstStatement(accountID: string, statementID: number): Promise<void>;
  MarkNothingOlder(accountID: string, statementID: number): Promise<void>;
  ResumeBackfill(accountID: string): Promise<void>;
  MarkUnavailable(accountID: string, from: string, to: string): Promise<void>;
  UnmarkUnavailable(accountID: string, from: string, to: string): Promise<void>;
  BuildExport(accountID: string): Promise<ExportView>;
  SaveExport(accountID: string, newCategoriesOK: boolean): Promise<boolean>;
  /** SaveSheet resolves to false when the user cancelled the dialog. */
  SaveSheet(): Promise<boolean>;
  ConfirmExport(accountID: string): Promise<void>;

  Transfers(): Promise<TransfersView>;
  ConfirmPair(r: PairRequest): Promise<void>;
  /** MirrorTo saves a pair rule only when r.Remember is set; without it r.Pattern is ignored. */
  MirrorTo(r: MirrorRequest): Promise<void>;
  NoneOfThese(rowID: number): Promise<void>;
  Unpair(id: number): Promise<void>;
  RemovePairRule(id: number): Promise<void>;
}

/** The events Go emits, with their data. */
export interface Events {
  "file:prepared": FileView;
  // A failed save of the files list ("Not saved: …"), or that the statement folder isn't watched, as Go's text.
  "file:notsaved": string;
  // Whether finex is working on new files from the statement folder. false comes after their folder:looked.
  "folder:reading": boolean;
  // A look at the statement folder that listed or committed a file, or changed Missing or Unrecognised.
  "folder:looked": FolderLook;
}

/** EventsOn subscribes to a Go event and returns the unsubscribe function. */
export type On = <E extends keyof Events>(name: E, callback: (data: Events[E]) => void) => () => void;

/** The parts of window.runtime the page uses. */
export interface Runtime {
  EventsOn: On;
  // Paths go to Go's OnFileDrop handler; the page callback gets them too.
  OnFileDrop(callback: (x: number, y: number, paths: string[]) => void, useDropTarget: boolean): void;
  // These colour the title bar only.
  WindowSetSystemDefaultTheme(): void;
  WindowSetLightTheme(): void;
  WindowSetDarkTheme(): void;
}

declare global {
  interface Window {
    // Wails sets these after the page's scripts may already be running.
    go?: { main?: { App?: GoApp } };
    runtime?: Runtime;
  }
}
