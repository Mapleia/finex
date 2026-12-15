package appcore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"finex/internal/ingest"
	"finex/internal/ledger"
)

// folderCommitKey is the switch for committing without a click; missing means on.
const folderCommitKey = "folder_commit"

// lookEvery is the time between two looks at the statement folder. A variable
// so tests can make their own looks.
var lookEvery = 5 * time.Second

// FolderView is the statement folder as the page shows it.
type FolderView struct {
	Path         string   // "" when no folder is chosen
	Commit       bool     // statements that pass every check are committed without a click
	Missing      bool     // the folder couldn't be listed at the last look
	Unrecognised []string // names in it finex reads no statement from, sorted, never nil
}

// FolderLook is what one look at the statement folder did.
type FolderLook struct {
	Folder             FolderView
	Committed, Waiting int // files committed, and files listed for the user
}

// folderState is what the looks at one chosen folder know. Choosing a folder
// and Start over replace it, so a look still running can tell. Only lookFolder
// changes it, under c.mu.
type folderState struct {
	seen    map[string]folderFile // by name, as of the last look
	tried   map[string]bool       // SHAs found unrecognised since the app started
	parsed  map[string]arrival    // by name, read by looks that couldn't land; valid until seen changes
	missing bool
	told    bool // the page knows the list can't be saved
	// restored means the folder was chosen before this start, so the first look
	// sees old files as new.
	restored bool
}

// folderFile is a file's state at a look.
type folderFile struct {
	size         int64
	mod          time.Time
	handled      bool // nothing left to do while size and mod stay the same
	unread       bool // it couldn't be read with this size and mod, which is logged
	unrecognised bool
}

// matches reports whether info gives the size and modified time f has.
func (f folderFile) matches(info os.FileInfo) bool {
	return f.size == info.Size() && f.mod.Equal(info.ModTime())
}

// arrival is a file of the folder after reading it.
type arrival struct {
	name, sha    string
	unread       bool // it couldn't be read, or changed since the look; the next look tries again
	old          bool // already remembered, with nothing to add
	unrecognised bool
	items        []arrivedItem // the files in it that get a card; nil when unrecognised
}

// arrivedItem is one parsed file: an arrival itself, or an entry of a zip.
type arrivedItem struct {
	src source
	sha string // "" when a zip entry couldn't be unpacked
	p   ingest.Preview
	msg string // read's message
}

// StatementFolder returns the statement folder and its switch.
func (c *Core) StatementFolder() (FolderView, error) {
	return call(c, "statement folder", c.folderView)
}

// folderView is StatementFolder for a caller that holds c.mu.
func (c *Core) folderView() (FolderView, error) {
	path, err := c.led.Setting(ledger.FolderSetting)
	if err != nil {
		return FolderView{}, err
	}
	commit, err := c.led.Setting(folderCommitKey)
	if err != nil {
		return FolderView{}, err
	}
	return c.folder.fill(FolderView{Path: path, Commit: commit != "off"}), nil
}

// fill returns v with what st's looks found.
func (st *folderState) fill(v FolderView) FolderView {
	v.Missing, v.Unrecognised = st.missing, []string{}
	for name, f := range st.seen {
		if f.unrecognised {
			v.Unrecognised = append(v.Unrecognised, name)
		}
	}
	slices.Sort(v.Unrecognised)
	return v
}

// SetStatementFolder makes path the statement folder, or turns it off for "".
// The files in it now will be listed and wait for the user. A path that isn't
// a readable folder is refused.
func (c *Core) SetStatementFolder(path string) (FolderView, error) {
	var present []string
	if path != "" {
		es, err := os.ReadDir(path)
		if err != nil {
			return FolderView{}, sentence(fmt.Errorf("This folder can't be read: %w", err))
		}
		for _, e := range es {
			if !e.IsDir() {
				present = append(present, foldName(e.Name()))
			}
		}
		slices.Sort(present)
		present = slices.Compact(present)
	}
	return call(c, "set statement folder", func() (FolderView, error) {
		if err := c.led.SetFolder(path, present); err != nil {
			return FolderView{}, err
		}
		c.folder = &folderState{}
		c.showReading(false)
		return c.folderView()
	})
}

// foldName gives names that Windows takes as equal one form. It may join a few
// names Windows tells apart, which only makes a file wait.
func foldName(name string) string { return strings.ToLower(strings.ToUpper(name)) }

// SetFolderCommit sets whether statements that pass every check are committed
// without a click. Files already waiting stay so.
func (c *Core) SetFolderCommit(on bool) error {
	return callErr(c, "set folder commit", func() error {
		v := ""
		if !on {
			v = "off"
		}
		return c.led.SetSetting(folderCommitKey, v)
	})
}

// watch starts the looks at the statement folder. The caller holds c.mu.
func (c *Core) watch() {
	c.watching = make(chan struct{})
	go c.watchFolder(lookEvery)
}

// watchFolder looks at the statement folder at every tick until the app
// closes, and then closes c.watching. Close doesn't wait for it: a look
// touches the ledger only under c.mu, after checking that the app isn't
// closing.
func (c *Core) watchFolder(every time.Duration) {
	defer close(c.watching)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-t.C:
			c.lookFolder()
		}
	}
}

// tellUnwatched sends the page, once, why a chosen folder isn't watched. It
// runs from PendingFiles, since the page doesn't listen for events until after
// Boot. The caller holds c.mu.
func (c *Core) tellUnwatched() {
	if !c.unwatched {
		return
	}
	if path, err := c.led.Setting(ledger.FolderSetting); err != nil || path == "" {
		return
	}
	c.unwatched = false
	c.emit("file:notsaved", "The statement folder isn't being watched, because the files list couldn't be read. Restart finex to try again.")
}

// lookFolder looks at the statement folder once. It reads the files that
// haven't changed since the look before and aren't handled, without c.mu, then
// lists and commits them under it. finex only ever reads in the folder. One
// call runs at a time.
func (c *Core) lookFolder() {
	c.mu.Lock()
	st := c.folder
	if c.ready() != nil || c.reading() {
		c.mu.Unlock()
		return
	}
	path, err := c.led.Setting(ledger.FolderSetting)
	var known map[string]bool
	if err == nil && path != "" {
		known, err = c.led.FolderFiles()
	}
	if err != nil {
		c.fail("statement folder", err)
	}
	c.mu.Unlock()
	if err != nil || path == "" {
		return
	}

	seen, names, scanErr := scanFolder(path, st.seen)
	found := c.readFolder(path, names, known, st)

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.folder != st || c.ready() != nil {
		return
	}
	if c.reading() { // its dates could hold a file back
		st.keep(found)
		return
	}
	before, err := c.folderView()
	if err != nil {
		c.fail("statement folder", err)
		st.keep(found)
		return
	}
	var look FolderLook
	busy := false
	if scanErr == nil {
		for _, f := range found {
			s := seen[f.name]
			s.handled, s.unread, s.unrecognised = !f.unread, f.unread, f.unrecognised
			seen[f.name] = s
		}
		if look, err = c.takeFolder(found, before.Commit); err != nil {
			st.keep(found)
			return
		}
		if st.seen != nil || !st.restored {
			for _, s := range seen { // a new file is read at the next look
				busy = busy || !s.handled && !s.unread
			}
		}
		st.seen, st.parsed, st.missing = seen, nil, false
	} else {
		st.missing = true
	}
	look.Folder = st.fill(before)
	if look.Committed+look.Waiting > 0 || look.Folder.Missing != before.Missing || !slices.Equal(look.Folder.Unrecognised, before.Unrecognised) {
		c.emit("folder:looked", look)
	}
	c.showReading(busy)
}

// showReading tells the page when finex starts and stops working on files from
// the statement folder. The caller holds c.mu.
func (c *Core) showReading(on bool) {
	if c.folderReading != on {
		c.folderReading = on
		c.emit("folder:reading", on)
	}
}

// keep holds on to what a look read but couldn't land, so the next one needn't
// parse it again. st.seen stays as it was, and a file is only read while it
// matches st.seen, so what is kept is still what the file holds.
func (st *folderState) keep(found []arrival) {
	if st.parsed == nil {
		st.parsed = map[string]arrival{}
	}
	for _, f := range found {
		if !f.unread {
			st.parsed[f.name] = f
		}
	}
}

// reading reports whether a listed file is still being read, so what it holds
// isn't known yet. The caller holds c.mu.
func (c *Core) reading() bool {
	return slices.ContainsFunc(c.files, func(e *fileEntry) bool { return e.view.Status == "reading" })
}

// scanFolder lists the files in dir that finex may read, given what the last
// look saw. names are the ones to read now: unchanged since then, and not
// handled.
func scanFolder(dir string, last map[string]folderFile) (seen map[string]folderFile, names []string, err error) {
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	seen = map[string]folderFile{}
	for _, e := range es {
		name := e.Name()
		if e.IsDir() || !hasExt(name, StatementExts...) && !hasExt(name, ".zip") {
			continue
		}
		// Stat, not e.Info: the listing's size can lag behind a file being written.
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			continue // gone since the listing, or locked
		}
		f, ok := last[name]
		if ok && f.matches(info) {
			if !f.handled {
				names = append(names, name)
			}
		} else {
			f = folderFile{size: info.Size(), mod: info.ModTime()}
		}
		seen[name] = f
	}
	return seen, names, nil
}

// readFolder reads the named files of dir, a few at a time, so only that many
// files' bytes are held, and takes those st keeps as they are. Results are in
// the order of names. The caller doesn't hold c.mu.
func (c *Core) readFolder(dir string, names []string, known map[string]bool, st *folderState) []arrival {
	out := make([]arrival, len(names))
	slots := make(chan struct{}, maxExtract)
	var wg sync.WaitGroup
	for i, name := range names {
		if a, ok := st.parsed[name]; ok {
			out[i] = a
			continue
		}
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			if c.ctx.Err() == nil { // closing: the results are dropped anyway
				out[i] = c.readArrival(filepath.Join(dir, name), st.seen[name], known, st)
			}
			out[i].name = name
		})
	}
	wg.Wait()
	return out
}

// readArrival reads the file at p and parses it, or the files in it, unless
// its SHA is remembered. saw is what the look saw of it: a file that has
// changed since is still being written, so it counts as unread. known is
// ledger.FolderFiles. A file found unrecognised earlier is parsed again once
// per start, which st.tried records. A failed read is logged once per size and
// modified time.
func (c *Core) readArrival(p string, saw folderFile, known map[string]bool, st *folderState) arrival {
	data, msg := readSource(p)
	switch msg {
	case "":
	case msgZipTooLarge:
		return arrival{unrecognised: true}
	default:
		if !saw.unread {
			c.fail("read file", errors.New(msg))
		}
		return arrival{unread: true}
	}
	if info, err := os.Stat(p); err != nil || !saw.matches(info) || int64(len(data)) != saw.size {
		return arrival{unread: true}
	}
	a := arrival{sha: ledger.FileSHA(data)}
	recognised, remembered := known[a.sha]
	if recognised || remembered && st.tried[a.sha] {
		a.old, a.unrecognised = true, !recognised
		return a
	}
	c.mu.Lock()
	if c.folder == st {
		c.showReading(true)
	}
	c.mu.Unlock()
	a.unrecognised = true
	for _, it := range c.unpack(p, data) {
		x := arrivedItem{src: it.src}
		if it.err == "" {
			x.sha = ledger.FileSHA(it.data)
		}
		x.p, x.msg = c.read(job{it: it})
		unsupported := x.msg == "" && x.p.Unsupported != ""
		if (it.err != "" || unsupported) && !hasExt(it.file, StatementExts...) {
			continue // a corrupt zip, a zip inside a zip, or no statement
		}
		a.unrecognised = a.unrecognised && unsupported
		a.items = append(a.items, x)
	}
	if a.unrecognised {
		a.items = nil // the file itself is named instead
	}
	return a
}

// listedFile is a file from the folder that this look put in the list. waits
// means it isn't committed whatever ingest.Hold says.
type listedFile struct {
	e     *fileEntry
	waits bool
}

// remembered is what ledger.RememberFolderFile stores for a SHA.
type remembered struct {
	name       string
	recognised bool
}

// takeFolder lists the items in found and, with commit, commits the ones
// nothing holds back. A file waits when it, or a file with the same bytes, was
// in the folder when that was chosen, or when it was unrecognised before. The
// new list and the remembered SHAs are stored in one transaction before any
// commit, so a file is never remembered without being kept; if that fails
// nothing is listed. The caller holds c.mu.
func (c *Core) takeFolder(found []arrival, commit bool) (FolderLook, error) {
	fail := func(err error) (FolderLook, error) { return FolderLook{}, c.fail("statement folder", err) }
	present, err := c.led.FolderPresent()
	if err != nil {
		return fail(err)
	}
	known, err := c.led.FolderFiles()
	if err != nil {
		return fail(err)
	}
	wasThere := map[string]bool{} // SHAs of the files, and of the entries, whose name was there at the choice
	for _, f := range found {
		if present[foldName(f.name)] {
			wasThere[f.sha] = true
			for _, x := range f.items {
				wasThere[x.sha] = true
			}
		}
	}
	delete(wasThere, "") // an unread file or entry matches nothing

	var listed []listedFile
	remember := map[string]remembered{} // by SHA
	files := slices.Clone(c.files)
	for _, f := range found {
		if f.sha == "" || f.old {
			continue
		}
		_, before := known[f.sha]
		for _, x := range f.items {
			_, was := known[x.sha]
			have, err := c.have(x.sha)
			if err != nil {
				c.files = files
				return fail(err)
			}
			skip := have || known[x.sha]
			if x.sha != "" {
				remember[x.sha] = remembered{x.src.name(), true}
				known[x.sha] = true
			}
			if skip {
				continue
			}
			id := c.newID()
			c.files = append(c.files, &fileEntry{view: readingView(id, x.src.name()), src: x.src, folder: true})
			e := c.settle(job{id, intake{src: x.src}}, x.p, x.msg)
			listed = append(listed, listedFile{e, before || was || wasThere[f.sha] || wasThere[x.sha]})
		}
		remember[f.sha] = remembered{f.name, !f.unrecognised}
		known[f.sha] = !f.unrecognised
	}
	if len(remember) == 0 {
		return FolderLook{}, nil
	}
	st := c.folder
	if err := c.atomic(func() error {
		err := c.savePending()
		for sha, f := range remember {
			if err == nil {
				err = c.led.RememberFolderFile(sha, f.name, f.recognised)
			}
		}
		if err != nil {
			return notSaved(msgListNotStored, err)
		}
		return nil
	}); err != nil {
		c.files = files
		err = c.fail("save folder files", err)
		if !st.told {
			st.told = true
			c.emit("file:notsaved", err.Error())
		}
		return FolderLook{}, err
	}
	st.told = false
	if st.tried == nil {
		st.tried = map[string]bool{}
	}
	for sha, f := range remember {
		if !f.recognised {
			st.tried[sha] = true
		}
	}
	if len(listed) == 0 {
		return FolderLook{}, nil
	}
	return c.commitListed(listed, commit), nil
}

// commitListed commits the listed files nothing holds back, when commit is
// on, and sends the page every new card. The caller holds c.mu and has stored
// the list.
func (c *Core) commitListed(listed []listedFile, commit bool) FolderLook {
	var look FolderLook
	c.reviseFiles() // so the other files' wallets are current for hold
	// Oldest first, since a month without transactions must follow the one before.
	oldestFirst := slices.Clone(listed)
	slices.SortStableFunc(oldestFirst, func(a, b listedFile) int { return a.e.from().Compare(b.e.from()) })
	for _, l := range oldestFirst {
		if l.waits || !commit || settled(l.e.view.Status) {
			continue
		}
		if msg := c.guard("commit folder file", func() { c.commitUnheld(l.e) }); msg != "" {
			l.e.failed = msg
		}
		if l.e.view.Status == "committed" {
			look.Committed++
		}
	}
	look.Waiting = len(listed) - look.Committed
	c.reviseFiles()
	for _, l := range listed {
		if slices.Contains(c.files, l.e) { // a committed one may have left the list
			c.emit("file:prepared", l.e.view)
		}
	}
	return look
}

// from returns the first day of e's first statement, or the zero time.
func (e *fileEntry) from() time.Time {
	if len(e.preview.Statements) == 0 {
		return time.Time{}
	}
	return e.preview.Statements[0].St.From
}

// have reports whether the file with that SHA is in the ledger or waiting in
// the list. An empty SHA is in neither. The caller holds c.mu.
func (c *Core) have(sha string) (bool, error) {
	if sha == "" {
		return false, nil
	}
	if slices.ContainsFunc(c.files, func(e *fileEntry) bool { return e.view.SHA == sha && e.view.Status != "committed" }) {
		return true, nil
	}
	_, ok, err := c.led.FileBySHA(sha)
	return ok, err
}

// commitUnheld commits e unless a rule holds it back. Any error leaves it in
// the list. The caller holds c.mu.
func (c *Core) commitUnheld(e *fileEntry) {
	reason, err := c.hold(e)
	if err != nil || reason != "" {
		return
	}
	if _, err := c.commit(e, true); err != nil {
		e.failed = c.fail("commit folder file", err).Error()
	}
}

// hold is ingest.Hold for e against every other file waiting in the list. An
// error is logged. The caller holds c.mu.
func (c *Core) hold(e *fileEntry) (string, error) {
	var waiting []ingest.Span
	for _, o := range c.files {
		if o == e || settled(o.view.Status) {
			continue
		}
		for _, pl := range o.preview.Statements {
			waiting = append(waiting, ingest.Span{AccountID: pl.AccountID, From: pl.St.From, To: pl.St.To})
		}
	}
	reason, err := ingest.Hold(c.reg, c.led, e.preview, waiting)
	if err != nil {
		err = c.fail("hold file", err)
	}
	return reason, err
}

// msgPasses is Waiting for a file nothing holds back that finex didn't commit.
const msgPasses = "every check passed, so commit it when you're ready"

// setWaiting works out e's Waiting again. The caller holds c.mu.
func (c *Core) setWaiting(e *fileEntry) {
	e.view.Waiting = ""
	if !e.folder || settled(e.view.Status) {
		return
	}
	reason, err := c.hold(e)
	if err != nil {
		reason = "finex couldn't check it"
	}
	if reason == "" && e.failed == "" { // a failed commit's error is in Message
		reason = msgPasses
	}
	e.view.Waiting = reason
}
