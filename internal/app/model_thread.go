package app

import (
	"context"
	"errors"
	"mime"
	"net/url"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/tk103331/roam/internal/client"
	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/id"
	"github.com/tk103331/roam/internal/proto"
)

// queuedPrompt is a message waiting for the live run to end.
type queuedPrompt struct {
	Text        string
	Attachments []proto.Attachment
	Uncertain   bool
	RequestID   string `json:",omitempty"`
}

// itemTarget is a thread or project a dialog acts on.
type itemTarget struct {
	Kind string // "thread" or i18n.T("project")
	ID   string
	Name string
}

// promptArgsState holds the values typed for a prompt's arguments.
type promptArgsState struct {
	Values [8]string
	Count  int
}

func (s *Session) selectThread(id string) {
	s.rightExpanded = false
	s.focusMode = false
	if id == s.selected {
		s.loadDetail(id)
		return
	}
	if s.draftSave != nil {
		s.draftSave()
		s.draftSave = nil
	}
	s.persistDrafts()
	s.saveAttachmentDraft()
	s.leaveTranscript()
	if s.filePicker != nil {
		s.closePalette()
	}
	s.selected = id
	s.find = threadFind{}
	s.focusDraftEnd, s.resumeDraft = false, false
	s.resetTerminals()
	s.mobileSurface = ""
	s.attachments = append([]proto.Attachment(nil), s.attachmentDrafts[id]...)
	s.resetFileIndex()
	s.closeFileEntry()
	s.fileEntryBusy = false
	s.agentCommands = nil
	s.agentCommandsThread = ""
	s.draft = s.drafts[id]
	for _, t := range s.threads {
		if t.ID == id {
			s.markSeen(t)
			break
		}
	}
	s.messages = nil
	s.detail = proto.ThreadDetail{}
	s.running = false
	s.gitNote = ""
	s.gitPR = ""
	s.branches = nil
	s.filesPath = ""
	s.filesEntries = nil
	s.filesSelected = ""
	s.fileSelected = ""
	s.file = proto.WorkspaceFile{}
	// File and patch tabs refer to resources in the old checkout.
	s.tabs = slices.DeleteFunc(s.tabs, func(tab string) bool { return s.fileTabs[tab] != nil || tab == "patch" })
	if s.fileTabs[s.surface] != nil || s.surface == "patch" {
		s.surface = ""
		if len(s.tabs) > 0 {
			s.surface = s.tabs[len(s.tabs)-1]
		}
	}
	s.fileTabs, s.treeView = nil, fileView{}
	s.patchDiffRev, s.patchDiffRunID, s.patchDiffPatch, s.patchDiffBusy = "", "", "", false
	s.patchDiffs, s.patchDiffsKey = nil, ""
	s.pullRequest = proto.PullRequest{}
	s.prDetail = ""
	s.pullRequests = nil
	s.prListDetail = ""
	s.resetSideChat()
	s.sideFor = ""
	s.prView = proto.PullRequestDetail{}
	s.prViewNumber = 0
	s.prNote = ""
	s.graph = nil
	s.workingDiff = ""
	s.workingFiles = nil
	s.workingPatches = nil
	s.diffFileIndex = 0
	s.rightLoadSeq++
	s.rightBusy = false
	s.rightErr = ""
	if surface := s.surface; surface != "" && s.rightOpen && !s.narrow && id != "" {
		s.openSurface(surface)
	}
	if id == "" {
		return
	}
	s.loadDetail(id)
	s.loadBranches(id)
}

// The Key closure holds the entire transcript. Keep only the list's measured
// position when leaving, and let FollowEnd start fresh for readers at the end.
func (s *Session) leaveTranscript() {
	s.promptTarget = ""
	if s.paletteScope == "Prompts" {
		s.closePalette()
	}
	if list := s.transcriptByID[s.selected]; list != nil {
		list.Key = nil
		if list.AtEnd() {
			delete(s.transcriptByID, s.selected)
		}
	}
}

// transcriptState keeps each thread's virtual list place independently.
func (s *Session) transcriptState() *ui.ListState {
	if s.selected == "" {
		return &s.transcriptList
	}
	if s.transcriptByID == nil {
		s.transcriptByID = map[string]*ui.ListState{}
	}
	if state := s.transcriptByID[s.selected]; state != nil {
		return state
	}
	state := &ui.ListState{}
	s.transcriptByID[s.selected] = state
	return state
}

func (s *Session) loadDetail(id string) {
	c := s.client()
	if c == nil || id == "" {
		return
	}
	s.detailLoadSeq++
	loadSeq, eventSeq := s.detailLoadSeq, s.detailEventSeq
	go func() {
		ctx, cancel := context.WithTimeout(s.lifetime, 20*time.Second)
		defer cancel()
		d, err := c.ThreadDetail(ctx, id)
		if err != nil {
			return
		}
		s.post(func() {
			if s.selected != id || s.client() != c || loadSeq != s.detailLoadSeq {
				return
			}
			// Events can overtake this HTTP response, especially through a
			// Relay tunnel. Keep their newer values while adding history
			// that was not present in the live transcript yet.
			live := eventSeq != s.detailEventSeq
			if live {
				for _, message := range s.messages {
					d.Messages = upsertProto(d.Messages, message)
				}
				sort.SliceStable(d.Messages, func(i, j int) bool {
					return d.Messages[i].CreatedAt.Before(d.Messages[j].CreatedAt)
				})
				if s.detail.Thread.ID == id {
					d.Thread = s.detail.Thread
				}
				for _, run := range s.detail.Runs {
					found := false
					for i := range d.Runs {
						if d.Runs[i].ID == run.ID {
							d.Runs[i], found = run, true
							break
						}
					}
					if !found {
						d.Runs = append(d.Runs, run)
					}
				}
			}
			s.detail = d
			s.messages = d.Messages
			s.find.dirty = true
			if !live {
				s.running = d.Thread.Status == proto.ThreadRunning
			}
			s.maybeFlush(id)
			s.newThreadProv = d.Thread.Provider
			s.newThreadModel = d.Thread.Model
			s.newThreadPerm = d.Thread.Permission
		})
	}()
}

func (s *Session) send() {
	id := s.selected
	text := strings.TrimSpace(s.draft)
	if id == "" || text == "" || s.client() == nil {
		return
	}
	attachments := s.attachments
	// TODO(view): dictation (speech recognition) is not available in MyGo yet.
	if s.draftSave != nil {
		s.draftSave()
		s.draftSave = nil
	}
	s.setDraft("")
	s.persistDrafts()
	s.attachments = nil
	s.saveAttachmentDraft()
	s.connErr = ""
	// A prompt sent while the agent works waits its turn here; the next
	// run finishes before the client posts it.
	_, submitting := s.inflight[id]
	if s.running || submitting {
		s.queued[id] = append(s.queued[id], queuedPrompt{Text: text, Attachments: attachments})
		_ = s.persistPendingMessages()
		return
	}
	s.sendPrompt(id, text, attachments)
}

// sendPrompt posts a prompt to a thread that has no live run.
func (s *Session) sendPrompt(threadID, text string, attachments []proto.Attachment) {
	prompt := queuedPrompt{Text: text, Attachments: attachments}
	if s.idempotentMessages {
		prompt.RequestID = id.New("send")
	}
	s.sendRequest(threadID, prompt)
}

func (s *Session) sendRequest(threadID string, prompt queuedPrompt) {
	reconcile := prompt.Uncertain
	if s.client() == nil || s.transportBlocked {
		s.queued[threadID] = append([]queuedPrompt{prompt}, s.queued[threadID]...)
		s.queuePaused = true
		_ = s.persistPendingMessages()
		return
	}
	attachments := prompt.Attachments
	ids := make([]string, 0, len(attachments))
	for _, a := range attachments {
		ids = append(ids, a.ID)
	}
	if threadID == s.selected {
		s.running = true
	}
	prompt.Uncertain = true
	s.inflight[threadID] = prompt
	if err := s.persistPendingMessages(); err != nil {
		delete(s.inflight, threadID)
		prompt.Uncertain = reconcile
		s.queued[threadID] = append([]queuedPrompt{prompt}, s.queued[threadID]...)
		s.queuePaused = true
		if threadID == s.selected {
			s.running = false
		}
		_ = s.persistPendingMessages()
		s.connErr = i18n.T("Could not save the pending message. It has not been sent: ") + err.Error()
		return
	}
	s.call(func(ctx context.Context, c *client.Client) error {
		var err error
		reconcile, err = deliverPrompt(ctx, c, threadID, prompt, ids, s.idempotentMessages)
		return err
	}, func(err error) {
		delete(s.inflight, threadID)
		if err != nil {
			if threadID == s.selected {
				s.running = false
			}
			s.connErr = friendlyError(err)
			// Keep the prompt rather than losing it to a failed request.
			s.queued[threadID] = append([]queuedPrompt{prompt}, s.queued[threadID]...)
			s.queuePaused = true
			s.connErr = i18n.T("Delivery could not be confirmed. Check the thread before editing and resending this message.")
			if client.IsAuthorizationError(err) {
				s.blockTransport(err)
			}
			_ = s.persistPendingMessages()
		} else {
			if reconcile && threadID == s.selected {
				s.loadDetail(threadID)
			} else {
				s.maybeFlush(threadID)
			}
		}
		s.persistPendingMessages()
	})
}

// deliverPrompt keeps a send recoverable across a dropped response or a
// transient relay failure. The receipt check prevents duplicate runs, and the
// retry reuses the request ID so a request that committed before the response
// was lost returns the existing run.
func deliverPrompt(ctx context.Context, c *client.Client, threadID string, prompt queuedPrompt,
	attachmentIDs []string, idempotent bool) (bool, error) {
	sendCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	_, err := c.SendWithRequest(sendCtx, threadID, prompt.Text, attachmentIDs, prompt.RequestID)
	cancel()
	if err == nil {
		return false, nil
	}
	if prompt.RequestID == "" || !idempotent || !retryableDeliveryError(err) {
		return false, err
	}
	recovered := true
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			timer := time.NewTimer(time.Duration(attempt) * 300 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return false, ctx.Err()
			case <-timer.C:
			}
		}
		receiptCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_, receiptErr := c.MessageReceipt(receiptCtx, threadID, prompt.RequestID)
		cancel()
		if receiptErr == nil {
			return recovered, nil
		}
		if client.IsAuthorizationError(receiptErr) {
			return false, receiptErr
		}
		sendCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		_, err = c.SendWithRequest(sendCtx, threadID, prompt.Text, attachmentIDs, prompt.RequestID)
		cancel()
		if err == nil {
			return recovered, nil
		}
		if !retryableDeliveryError(err) {
			return false, err
		}
	}
	return false, err
}

func retryableDeliveryError(err error) bool {
	if client.IsAuthorizationError(err) {
		return false
	}
	var apiErr *client.APIError
	if errors.As(err, &apiErr) {
		return apiErr.Status == 429 || apiErr.Status >= 500
	}
	return true
}

// maybeFlush starts the thread's next queued prompt once it is idle and
// on screen.
func (s *Session) maybeFlush(threadID string) {
	if threadID != s.selected || s.running || s.queuePaused || s.transportBlocked {
		return
	}
	queue := s.queued[threadID]
	if len(queue) == 0 || queue[0].Uncertain {
		return
	}
	if _, waiting := s.inflight[threadID]; waiting {
		return
	}
	next := queue[0]
	s.queued[threadID] = queue[1:]
	s.sendPrompt(threadID, next.Text, next.Attachments)
	_ = s.persistPendingMessages()
}

// currentQueue is the open thread's waiting prompts. The stored queue is
// the only copy: a view reads it directly instead of keeping a mirror
// that every mutation would have to refresh.
func (s *Session) currentQueue() []queuedPrompt {
	return s.queued[s.selected]
}

// checkQueuedDelivery reads only. A missing receipt is not proof that an
// earlier POST cannot still commit; the original key must be retained.
func (s *Session) checkQueuedDelivery(threadID, requestID string) {
	if requestID == "" || !s.idempotentMessages || s.client() == nil || s.transportBlocked {
		return
	}
	key := threadID + "/" + requestID
	if s.receiptChecks[key] {
		return
	}
	if s.receiptChecks == nil {
		s.receiptChecks = map[string]bool{}
	}
	s.receiptChecks[key] = true
	s.call(func(ctx context.Context, c *client.Client) error {
		_, err := c.MessageReceipt(ctx, threadID, requestID)
		return err
	}, func(err error) {
		delete(s.receiptChecks, key)
		if err != nil {
			var apiErr *client.APIError
			if errors.As(err, &apiErr) && apiErr.Status == 404 {
				s.connErr = i18n.T("No receipt yet. Retry the same request to confirm delivery without starting it twice.")
			} else if client.IsAuthorizationError(err) {
				s.blockTransport(err)
			} else {
				s.connErr = friendlyError(err)
			}
			return
		}
		for i, prompt := range s.queued[threadID] {
			if prompt.RequestID == requestID {
				queue := s.queued[threadID]
				s.queued[threadID] = append(queue[:i:i], queue[i+1:]...)
				break
			}
		}
		s.connErr = ""
		_ = s.persistPendingMessages()
		if threadID == s.selected {
			s.loadDetail(threadID)
		}
	})
}

func (s *Session) retryQueuedRequest(threadID, requestID string) {
	if requestID == "" || !s.idempotentMessages || s.transportBlocked || s.client() == nil {
		return
	}
	if _, waiting := s.inflight[threadID]; waiting {
		return
	}
	for i, prompt := range s.queued[threadID] {
		if prompt.RequestID == requestID && prompt.Uncertain {
			queue := s.queued[threadID]
			s.queued[threadID] = append(queue[:i:i], queue[i+1:]...)
			s.connErr = ""
			s.sendRequest(threadID, prompt)
			_ = s.persistPendingMessages()
			return
		}
	}
}

// dropQueued removes the queued prompt at i.
func (s *Session) dropQueued(i int) {
	id := s.selected
	queue := s.queued[id]
	if i < 0 || i >= len(queue) {
		return
	}
	removed := queue[i]
	s.queued[id] = append(queue[:i:i], queue[i+1:]...)
	_ = s.persistPendingMessages()
	if !removed.Uncertain {
		s.discardAttachments(removed.Attachments)
	}
}

// pickAttachments opens the system's file picker for the composer.
func (s *Session) pickAttachments() {
	if s.client() == nil {
		return
	}
	s.connErr = ""
	s.pickFiles(func(paths []string) {
		if len(paths) == 0 {
			return
		}
		s.attachFiles(filesFromPaths(paths))
	})
}

// attachPaths takes files dropped on the composer, as file:// URLs or
// paths.
func (s *Session) attachPaths(uris []string) {
	s.attachFiles(filesFromPaths(droppedPaths(uris)))
}

// attachFiles uploads picked files and shows them above the composer.
func (s *Session) attachFiles(files []pickedFile) {
	threadID := s.selected
	s.uploadFiles(files, &s.connErr, func(attachment proto.Attachment) {
		if s.selected != threadID {
			s.addAttachmentDraft(threadID, attachment)
			return
		}
		s.attachments = append(s.attachments, attachment)
		s.saveAttachmentDraft()
	})
}

// pickNewThreadAttachments stages files before the thread exists. The files
// belong to the environment, not to an existing thread, and move onto the new
// thread after creation.
func (s *Session) pickNewThreadAttachments() {
	if s.client() == nil {
		return
	}
	s.connErr = ""
	s.pickFiles(func(paths []string) {
		if len(paths) == 0 {
			return
		}
		s.attachNewThreadFiles(filesFromPaths(paths))
	})
}

func (s *Session) attachNewThreadPaths(uris []string) {
	s.attachNewThreadFiles(filesFromPaths(droppedPaths(uris)))
}

func (s *Session) attachNewThreadFiles(files []pickedFile) {
	s.uploadFiles(files, &s.connErr, func(attachment proto.Attachment) {
		s.newThreadFiles = append(s.newThreadFiles, attachment)
	})
}

// uploadFiles captures the connection at drop time and delivers results on the UI thread.
func (s *Session) uploadFiles(files []pickedFile, errText *string, accept func(proto.Attachment)) {
	c := s.client()
	if c == nil || len(files) == 0 {
		return
	}
	*errText = ""
	for _, f := range files {
		go func() {
			ctx, cancel := context.WithTimeout(s.lifetime, 60*time.Second)
			defer cancel()
			src, err := f.open()
			if err != nil {
				s.post(func() { *errText = i18n.T("Could not read ") + f.Name + ": " + err.Error() })
				return
			}
			attachment, uploadErr := c.Upload(ctx, f.Name, f.MIME, src)
			_ = src.Close()
			if f.Temporary && f.Path != "" {
				_ = os.Remove(f.Path)
			}
			s.post(func() {
				if uploadErr != nil {
					*errText = friendlyError(uploadErr)
					return
				}
				accept(attachment)
			})
		}()
	}
}

func (s *Session) removeNewThreadAttachment(id string) {
	files := s.newThreadFiles
	next := make([]proto.Attachment, 0, len(files))
	for _, attachment := range files {
		if attachment.ID != id {
			next = append(next, attachment)
		}
	}
	s.newThreadFiles = next
	s.discardAttachments([]proto.Attachment{{ID: id}})
}

func (s *Session) saveAttachmentDraft() {
	s.saveAttachmentDraftFor(s.selected, s.attachments)
}

func (s *Session) removeAttachmentDraft(threadID string) {
	if _, ok := s.attachmentDrafts[threadID]; ok {
		s.saveAttachmentDraftFor(threadID, nil)
	}
}

// An upload can finish after the user has switched threads.
func (s *Session) addAttachmentDraft(threadID string, attachment proto.Attachment) {
	files := s.attachmentDrafts[threadID]
	s.saveAttachmentDraftFor(threadID, append(files, attachment))
}

func (s *Session) saveAttachmentDraftFor(threadID string, attachments []proto.Attachment) {
	if threadID == "" {
		return
	}
	drafts := s.attachmentDrafts
	next := make(map[string][]proto.Attachment, len(drafts)+1)
	for id, files := range drafts {
		next[id] = files
	}
	if len(attachments) == 0 {
		delete(next, threadID)
	} else {
		next[threadID] = append([]proto.Attachment(nil), attachments...)
	}
	s.attachmentDrafts = next
	if s.store != nil {
		_ = storeJSON(s.store, "attachmentDrafts", next)
	}
}

// isExpanded reports whether a transcript detail is open, falling back to
// def until the reader opens or closes it.
func (s *Session) isExpanded(key string, def bool) bool {
	if open, ok := s.expanded[key]; ok {
		return open
	}
	return def
}

// setExpanded opens or closes a transcript detail.
func (s *Session) setExpanded(key string, open bool) {
	next := make(map[string]bool, len(s.expanded)+1)
	for k, v := range s.expanded {
		next[k] = v
	}
	next[key] = open
	s.expanded = next
}

// TODO(view): dictation (speech recognition) is not available in MyGo yet;
// the composer's dictation button and the toggleDictation/stopDictation
// entry points of the old client are gone.

// removeAttachment drops a file from the composer and the environment.
func (s *Session) removeAttachment(id string) {
	list := s.attachments
	next := make([]proto.Attachment, 0, len(list))
	for _, attachment := range list {
		if attachment.ID != id {
			next = append(next, attachment)
		}
	}
	s.attachments = next
	s.saveAttachmentDraft()
	s.discardAttachments([]proto.Attachment{{ID: id}})
}

// discardAttachments deletes uploaded files that were never sent.
func (s *Session) discardAttachments(attachments []proto.Attachment) {
	c := s.client()
	if c == nil || len(attachments) == 0 {
		return
	}
	for _, attachment := range attachments {
		id := attachment.ID
		go func() {
			ctx, cancel := context.WithTimeout(s.lifetime, 10*time.Second)
			defer cancel()
			_ = c.DeleteUpload(ctx, id)
		}()
	}
}

func (s *Session) stop() {
	id := s.selected
	if id == "" {
		return
	}
	// Stop ends the turn and what was queued behind it.
	queued := s.queued[id]
	s.queued[id] = nil
	_ = s.persistPendingMessages()
	for _, prompt := range queued {
		if !prompt.Uncertain {
			s.discardAttachments(prompt.Attachments)
		}
	}
	s.call(func(ctx context.Context, c *client.Client) error {
		_, err := c.Stop(ctx, id)
		return err
	}, func(error) {})
}

// openRuns lists the open thread's runs.
func (s *Session) openRuns() {
	if s.selected == "" {
		return
	}
	s.connErr = ""
	s.showRuns = true
}

func (s *Session) closeRuns() {
	s.showRuns = false
}

// openRunDiff shows what one run changed, from its checkpoint, in the
// panel's Diff tab beside the conversation.
func (s *Session) openRunDiff(runID string) {
	id := s.selected
	if id == "" || runID == "" {
		return
	}
	s.closeRuns()
	subject := i18n.T("Run")
	short := ""
	for _, run := range s.detail.Runs {
		if run.ID != runID {
			continue
		}
		subject = i18n.T("Run") + " · " + runModelLabel(run)
		short = run.StartedAt.Local().Format("15:04")
		break
	}
	s.openRunDiffTab(runID, subject, short)
}

// askRestoreRun confirms reverting the checkout to a run's checkpoint.
func (s *Session) askRestoreRun(runID string) {
	if runID == "" {
		return
	}
	s.closeRuns()
	s.pendingRestore = runID
	s.showRestore = true
}

// restoreRun puts the working tree back to the selected checkpoint.
func (s *Session) restoreRun() {
	id := s.selected
	runID := s.pendingRestore
	if id == "" || runID == "" {
		return
	}
	s.showRestore = false
	s.call(func(ctx context.Context, c *client.Client) error {
		_, _, err := c.RestoreRun(ctx, id, runID)
		return err
	}, func(err error) {
		if id != s.selected {
			return
		}
		if err != nil {
			s.connErr = friendlyError(err)
			return
		}
		s.pendingRestore = ""
		s.checkoutChanged()
		s.loadDetail(id)
		s.loadWorkingDiff(id)
	})
}

// runGitAction commits, pushes, or opens a pull request for the selected
// thread's checkout, then reports what happened in the Changes dialog.
func (s *Session) runGitAction(action proto.GitAction) {
	id := s.selected
	c := s.client()
	if id == "" || c == nil || s.gitBusy {
		return
	}
	in := proto.GitActionInput{Action: action, Message: strings.TrimSpace(s.gitMessage)}
	s.gitBusy = true
	s.gitNote = i18n.T("Working…")
	s.gitPR = ""
	go func() {
		ctx, cancel := context.WithTimeout(s.lifetime, 2*time.Minute)
		defer cancel()
		res, err := c.GitAction(ctx, id, in)
		s.post(func() {
			s.gitBusy = false
			if err != nil {
				s.gitNote = friendlyError(err)
				return
			}
			if d := s.detail; d.Thread.ID == id {
				st := res.Status
				d.Git = &st
				s.detail = d
			}
			if res.CommitSHA != "" {
				s.gitMessage = ""
			}
			var parts []string
			if res.CommitSHA != "" {
				parts = append(parts, i18n.T("Committed ")+shortID(res.CommitSHA))
			}
			if res.NoChanges {
				parts = append(parts, i18n.T("No changes to commit"))
			}
			if res.Pushed {
				parts = append(parts, i18n.T("Pushed ")+res.Branch)
			}
			if res.PRURL != "" {
				s.gitPR = res.PRURL
				if res.PRExisted {
					parts = append(parts, i18n.T("Pull request already open"))
				} else {
					parts = append(parts, i18n.T("Pull request created"))
				}
			}
			if len(parts) == 0 {
				parts = append(parts, "Done")
			}
			s.gitNote = strings.Join(parts, " · ")
			if action == proto.GitCommitPR {
				s.loadPullRequest(id)
			}
		})
	}()
}

func (s *Session) openMobileCommit(newBranch bool) {
	files := s.workingFiles
	selected := make([]string, 0, len(files))
	for _, file := range files {
		selected = append(selected, file.Path)
	}
	s.mobileCommitFiles = selected
	s.mobileCommitNewBranch = newBranch
	s.mobileCommitOpen = true
	if id := s.selected; id != "" {
		s.loadWorkingDiff(id)
	}
}

func (s *Session) toggleMobileCommitFile(path string) {
	files := s.mobileCommitFiles
	for i, item := range files {
		if item == path {
			s.mobileCommitFiles = append(files[:i:i], files[i+1:]...)
			return
		}
	}
	s.mobileCommitFiles = append(files, path)
}

func (s *Session) setAllMobileCommitFiles(selectAll bool) {
	files := s.workingFiles
	selected := make([]string, 0, len(files))
	if selectAll {
		for _, file := range files {
			selected = append(selected, file.Path)
		}
	}
	s.mobileCommitFiles = selected
}

// confirmMobileCommit sends the phone's commit: the files it picked, on
// the branch it names.
func (s *Session) confirmMobileCommit() {
	s.commitMobileFiles(proto.GitCommitPush)
}

// commitMobileFiles commits the files the phone picked, and pushes them
// when the action says so.
func (s *Session) commitMobileFiles(action proto.GitAction) {
	id := s.selected
	if id == "" || s.gitBusy {
		return
	}
	branch := strings.TrimSpace(s.branchName)
	if s.mobileCommitNewBranch && branch == "" {
		s.gitNote = i18n.T("Name the branch first.")
		return
	}
	s.gitBusy = true
	s.gitNote = i18n.T("Working…")
	s.gitPR = ""
	newBranch := s.mobileCommitNewBranch
	files := s.mobileCommitFiles
	message := strings.TrimSpace(s.gitMessage)
	go func() {
		ctx, cancel := context.WithTimeout(s.lifetime, 2*time.Minute)
		defer cancel()
		c := s.client()
		if newBranch {
			if _, err := c.CreateBranch(ctx, id, branch); err != nil {
				s.post(func() {
					s.gitBusy = false
					s.gitNote = friendlyError(err)
				})
				return
			}
		}
		res, err := c.GitAction(ctx, id, proto.GitActionInput{
			Action:  action,
			Message: message,
			Files:   files,
		})
		s.post(func() {
			s.gitBusy = false
			if err != nil {
				s.gitNote = friendlyError(err)
				return
			}
			s.mobileCommitOpen = false
			s.mobileCommitNewBranch = false
			s.branchName = ""
			s.gitMessage = ""
			if d := s.detail; d.Thread.ID == id {
				st := res.Status
				d.Git = &st
				s.detail = d
			}
			var parts []string
			if res.CommitSHA != "" {
				parts = append(parts, i18n.T("Committed ")+shortID(res.CommitSHA))
			}
			if res.NoChanges {
				parts = append(parts, i18n.T("No changes to commit"))
			}
			if res.Pushed {
				parts = append(parts, i18n.T("Pushed ")+res.Branch)
			}
			if len(parts) == 0 {
				parts = append(parts, "Done")
			}
			s.gitNote = strings.Join(parts, " · ")
			s.loadDetail(id)
			s.loadWorkingDiff(id)
		})
	}()
}

// setDraft stores the composer's text for the selected thread and
// remembers it for the next visit.
func (s *Session) setDraft(text string) {
	s.draft = text
	if strings.Contains(text, "@") {
		s.ensureFileIndex()
	}
	if strings.HasPrefix(strings.TrimSpace(text), "/") {
		s.ensureAgentCommands()
	}
	// The sidebar's draft marker can wait for a pause; updating it on
	// every key would rebuild the list under the composer.
	if s.draftSave != nil {
		s.draftSave()
	}
	s.draftSave = s.after(1200*time.Millisecond, func() {
		s.persistDrafts()
		s.draftSave = nil
	})
}

// persistDrafts records the selected thread's text and writes every
// thread's draft to the app's storage.
func (s *Session) persistDrafts() {
	id := s.selected
	drafts := s.drafts
	next := make(map[string]string, len(drafts)+1)
	for k, v := range drafts {
		next[k] = v
	}
	if id != "" {
		if text := s.draft; strings.TrimSpace(text) == "" {
			delete(next, id)
		} else {
			next[id] = text
		}
	}
	s.drafts = next
	_ = storeJSON(s.store, "drafts", next)
}

// draftFor is a thread's unsent text when it is not the open one.
func (s *Session) draftFor(id string) string {
	if id == s.selected && (s.manager == nil || s.manager.active == s) {
		return ""
	}
	return s.drafts[id]
}

// threadPinned reports whether a thread is pinned to its project's top.
func (s *Session) threadPinned(id string) bool {
	return s.pinned[id]
}

// togglePin pins or unpins a thread.
func (s *Session) togglePin(t proto.Thread) {
	next := make(map[string]bool, len(s.pinned)+1)
	for k, v := range s.pinned {
		next[k] = v
	}
	if next[t.ID] {
		delete(next, t.ID)
	} else {
		next[t.ID] = true
	}
	s.pinned = next
	_ = storeJSON(s.store, "pinnedThreads", next)
}

// pasteAttachments takes images and files pasted into the composer.
func (s *Session) pasteAttachments(event pasteEvent) {
	files := make([]pickedFile, 0, len(event.Files))
	for _, pasted := range event.Files {
		data := append([]byte(nil), pasted.Data...)
		name := strings.TrimSpace(pasted.Name)
		if name == "" {
			name = "pasted-" + time.Now().Format("20060102-150405")
			if exts, err := mime.ExtensionsByType(pasted.MIME); err == nil && len(exts) > 0 {
				name += exts[0]
			} else if strings.HasPrefix(pasted.MIME, "image/") {
				name += ".png"
			}
		}
		files = append(files, pickedFile{Name: name, MIME: pasted.MIME, Size: int64(len(data)), Data: data})
	}
	s.attachFiles(files)
	if len(event.URIs) > 0 {
		s.attachPaths(event.URIs)
	}
}

// ensureAgentCommands loads workspace skills and custom commands once.
func (s *Session) ensureAgentCommands() {
	id := s.selected
	if id == "" || s.agentCommandsThread == id || s.agentCommandsBusy {
		return
	}
	c := s.client()
	if c == nil {
		return
	}
	s.agentCommandsBusy = true
	go func() {
		ctx, cancel := context.WithTimeout(s.lifetime, 20*time.Second)
		defer cancel()
		commands, err := c.AgentCommands(ctx, id)
		s.post(func() {
			s.agentCommandsBusy = false
			if err != nil || s.selected != id {
				return
			}
			s.agentCommands = commands
			s.agentCommandsThread = id
		})
	}()
}

func (s *Session) resetFileIndex() {
	s.fileIndexSeq++
	s.fileIndex, s.fileIndexThread = nil, ""
	s.fileIndexBusy, s.fileIndexErr = false, ""
	if s.filePicker != nil {
		s.filePicker = &filePicker{}
		s.paletteRow = -1
		s.ensureFileIndex()
	}
}

// The composer and Quick Open share one index for the current checkout.
func (s *Session) ensureFileIndex() {
	id := s.selected
	if id == "" || s.fileIndexThread == id || s.fileIndexBusy {
		return
	}
	c := s.client()
	if c == nil {
		s.fileIndexErr = i18n.T("Not connected")
		return
	}
	s.fileIndexBusy, s.fileIndexErr = true, ""
	seq := s.fileIndexSeq
	go func() {
		ctx, cancel := context.WithTimeout(s.lifetime, 30*time.Second)
		defer cancel()
		entries, err := c.FilesRecursive(ctx, id)
		s.post(func() {
			if seq != s.fileIndexSeq || s.selected != id {
				return
			}
			s.fileIndexBusy = false
			if err != nil {
				s.fileIndexErr = friendlyError(err)
				return
			}
			s.fileIndex = entries
			s.fileIndexThread = id
		})
	}()
}

// rememberThreads records the threads a snapshot first shows as seen, so
// only later completions mark one unread.
func (s *Session) rememberThreads(threads []proto.Thread) {
	seen := s.seen
	next := make(map[string]time.Time, len(seen)+len(threads))
	for id, at := range seen {
		next[id] = at
	}
	for _, t := range threads {
		if _, ok := next[t.ID]; !ok {
			next[t.ID] = t.UpdatedAt
		}
	}
	s.seen = next
}

// markSeen records that the reader has the thread's latest activity.
func (s *Session) markSeen(t proto.Thread) {
	seen := s.seen
	if at, ok := seen[t.ID]; ok && !t.UpdatedAt.After(at) {
		return
	}
	next := make(map[string]time.Time, len(seen)+1)
	for id, at := range seen {
		next[id] = at
	}
	next[t.ID] = t.UpdatedAt
	s.seen = next
}

// threadUnread reports whether a thread finished work after the reader
// last saw it.
func (s *Session) threadUnread(t proto.Thread) bool {
	if (t.ID == s.selected && (s.manager == nil || s.manager.active == s)) || t.Status == proto.ThreadRunning {
		return false
	}
	at, ok := s.seen[t.ID]
	return ok && t.UpdatedAt.After(at)
}

// projectCollapsed reports whether a project's threads are folded away.
func (s *Session) projectCollapsed(id string) bool {
	return s.sidebarCollapsed[id]
}

// setProjectCollapsed folds a project's threads and remembers the choice.
func (s *Session) setProjectCollapsed(id string, collapsed bool) {
	next := make(map[string]bool, len(s.sidebarCollapsed)+1)
	for k, v := range s.sidebarCollapsed {
		next[k] = v
	}
	next[id] = collapsed
	s.sidebarCollapsed = next
	_ = storeJSON(s.store, "sidebarCollapsed", next)
}

// statusSectionCollapsed keeps Working and Projects open, and Settled
// folded until the reader chooses otherwise.
func (s *Session) statusSectionCollapsed(id string) bool {
	collapsedState := s.sidebarCollapsed
	if s.manager != nil {
		collapsedState = s.manager.inboxCollapsed
	}
	if collapsed, ok := collapsedState[id]; ok {
		return collapsed
	}
	return id == "settled"
}

func (s *Session) setStatusSectionCollapsed(id string, collapsed bool) {
	current := s.sidebarCollapsed
	store := s.store
	if s.manager != nil {
		current = s.manager.inboxCollapsed
		store = s.manager.store
	}
	next := make(map[string]bool, len(current)+1)
	for k, v := range current {
		next[k] = v
	}
	next[id] = collapsed
	if s.manager != nil {
		s.manager.inboxCollapsed = next
	} else {
		s.sidebarCollapsed = next
	}
	_ = storeJSON(store, "inboxCollapsed", next)
}

// setRightOpen shows or hides the right panel and remembers it.
func (s *Session) setRightOpen(open bool) {
	if open {
		s.showSurface(s.surface)
		return
	}
	s.rightOpen = false
	s.rightExpanded = false
	_ = s.store.SetItem("rightOpen", "false")
}

// terminalInvalidate asks the UI for a frame after terminal output
// changed, from the terminal's reader goroutine.
func (s *Session) terminalInvalidate() {
	if s.post != nil {
		s.post(func() {})
	}
}

// Detach the client without killing the shells in the environment.
func (s *Session) resetTerminals() {
	s.terminalSeq++
	s.terminalHub.close()
	s.terminalBusy, s.terminalErr = false, ""
	s.terminalSession, s.terminals = proto.TerminalSession{}, nil
	s.detachedTerminals = nil
}

// Serialize shell changes and discard replies from a previous attachment,
// even if the user has already navigated back to the same thread.
func (s *Session) terminalAction(run func(context.Context, *client.Client) error, apply func()) {
	if s.selected == "" || s.terminalBusy || s.client() == nil {
		return
	}
	seq, id := s.terminalSeq, s.selected
	s.terminalBusy, s.terminalErr = true, ""
	s.call(run, func(err error) {
		if s.terminalSeq != seq || s.selected != id {
			return
		}
		s.terminalBusy = false
		if err != nil {
			s.terminalErr = friendlyError(err)
			return
		}
		apply()
	})
}

// openTerminal starts or reattaches the thread's most recent live shell.
func (s *Session) openTerminal() {
	id := s.selected
	var sessions []proto.TerminalSession
	var active proto.TerminalSession
	s.terminalAction(func(ctx context.Context, c *client.Client) error {
		var err error
		sessions, err = c.Terminals(ctx, id)
		if err != nil {
			return err
		}
		for _, session := range sessions {
			if !session.Exited {
				active = session
			}
		}
		if active.ID == "" {
			active, err = c.EnsureTerminal(ctx, id)
			if err != nil {
				return err
			}
			sessions = append(sessions, active)
		}
		return nil
	}, func() {
		s.terminals, s.terminalSession = sessions, active
		s.revealTab = true
	})
}

// runProviderCommand runs a provider setup command in the thread's shell,
// or copies it when no thread is open.
func (s *Session) runProviderCommand(command string) {
	command = strings.TrimSpace(command)
	if command == "" {
		return
	}
	id := s.selected
	if id == "" {
		s.setClipboard(command)
		s.connErr = i18n.T("Copied “") + command + i18n.T("”. Open a thread to run it in its terminal.")
		return
	}
	s.showSurface("terminal")
	active := s.terminalSession
	s.call(func(ctx context.Context, c *client.Client) error {
		if active.ID != "" && !active.Exited {
			return c.TerminalInput(ctx, active.ID, command+"\n")
		}
		session, err := c.EnsureTerminal(ctx, id)
		if err != nil {
			return err
		}
		return c.TerminalInput(ctx, session.ID, command+"\n")
	}, func(err error) {
		if err != nil {
			s.setClipboard(command)
			s.connErr = friendlyError(err) + i18n.T(" — copied “") + command + i18n.T("” instead.")
		}
	})
}

// newTerminal opens another shell tab for the thread.
func (s *Session) newTerminal() {
	id := s.selected
	var session proto.TerminalSession
	s.terminalAction(func(ctx context.Context, c *client.Client) error {
		var err error
		session, err = c.NewTerminal(ctx, id)
		return err
	}, func() {
		s.terminals = append(s.terminals, session)
		s.terminalSession = session
		s.revealTab = true
	})
}

// Closing a tab only detaches the client. Keep the shell in the list so
// the panel's add menu can reattach it while other terminals are open.
func (s *Session) detachTerminal(id string) {
	if s.detachedTerminals == nil {
		s.detachedTerminals = make(map[string]bool)
	}
	s.detachedTerminals[id] = true
	s.terminalHub.closeSession(id)
	if s.terminalSession.ID != id {
		return
	}
	s.terminalSession = proto.TerminalSession{}
	pastClosed := false
	for _, term := range s.terminals {
		if term.ID == id {
			pastClosed = true
		}
		if s.detachedTerminals[term.ID] {
			continue
		}
		s.terminalSession = term
		if pastClosed {
			break
		}
	}
	s.revealTab = true
}

// endTerminal is an explicit request to remove a shell on the server.
func (s *Session) endTerminal(old string, restart bool) {
	i := slices.IndexFunc(s.terminals, func(t proto.TerminalSession) bool { return t.ID == old })
	if i < 0 {
		return
	}
	s.terminalAction(func(ctx context.Context, c *client.Client) error {
		return c.CloseTerminal(ctx, old)
	}, func() {
		s.detachTerminal(old)
		delete(s.detachedTerminals, old)
		s.terminals = slices.Delete(s.terminals, i, i+1)
		if restart {
			s.newTerminal()
		} else if s.terminalSession.ID == "" {
			s.closeSurface("terminal")
		}
	})
}

func (s *Session) restartTerminal() { s.endTerminal(s.terminalSession.ID, true) }

// goBrowser opens a URL in the right panel's web view.
func (s *Session) goBrowser(raw string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		s.browserNote = i18n.T("Enter an http or https address.")
		return
	}
	s.browserNote = ""
	s.browserInput = u.String()
	s.browserURL = u.String()
}

// openSurface switches the right panel to a surface, or to the picker
// when name is empty. The panel keeps a tab for every surface the reader
// opened.
func (s *Session) openSurface(name string) {
	if name != s.surface {
		s.rightLoadSeq++
		s.rightBusy = false
	}
	s.surface = name
	s.revealTab = true
	if name == "" {
		// The picker: the surfaces this thread offers. The reader picks
		// one in the panel's own menu; the tab strip shows what is open.
		return
	}
	if !slices.Contains(s.tabs, name) {
		s.tabs = append(s.tabs, name)
	}
	s.rightErr = ""
	if tab := s.fileTabs[name]; tab != nil && tab.stale {
		s.loadFileTab(name)
	}
	switch name {
	case "files":
		if s.fileSelected == "" {
			s.loadFiles(s.filesPath)
		}
	case "diff":
		if id := s.selected; id != "" {
			s.loadWorkingDiff(id)
		}
	case "pr":
		s.loadPullRequest(s.selected)
	case "graph":
		s.loadGraph(s.selected)
	case "terminal":
		if s.terminalSession.ID == "" {
			s.openTerminal()
		}
	case "linked":
		s.loadPullRequests(s.selected)
	case "preview":
		s.loadPreviewServers()
	case "device":
		s.loadDevices()
	case "chat", "sidechat":
		s.openSideChat()
	}
}

// closeSurface closes a tab and moves to the one beside it.
func (s *Session) closeSurface(name string) {
	i := slices.Index(s.tabs, name)
	if i < 0 {
		return
	}
	if name == "terminal" {
		s.resetTerminals()
	}
	delete(s.fileTabs, name)
	s.tabs = append(s.tabs[:i:i], s.tabs[i+1:]...)
	if s.surface != name {
		return
	}
	if len(s.tabs) == 0 {
		s.openSurface("")
	} else {
		s.openSurface(s.tabs[min(i, len(s.tabs)-1)])
	}
}

func (s *Session) closeMobileSurface() {
	s.rightLoadSeq++
	s.rightBusy = false
	if s.surface == "terminal" {
		s.resetTerminals()
	}
	s.mobileSurface = ""
}

// setRightWidth resizes and remembers the surfaces panel.
func (s *Session) setRightWidth(width float32) {
	minWidth, maxWidth := float32(300), float32(680)
	// The view clamps the panel to the window's width when it lays the
	// workspace out.
	if width < minWidth {
		width = minWidth
	}
	if width > maxWidth {
		width = maxWidth
	}
	s.rightWidth = width
	_ = s.store.SetItem("rightWidth", strconv.FormatFloat(float64(width), 'f', 1, 64))
}

// Only the latest request for the visible panel owns its loading and
// error indicators. An older directory listing must not dismiss a file.
func (s *Session) loadPanel(id string, run func(context.Context, *client.Client) error, apply func()) {
	if id == "" || id != s.selected || s.client() == nil {
		return
	}
	s.rightLoadSeq++
	seq := s.rightLoadSeq
	s.rightBusy, s.rightErr = true, ""
	s.call(run, func(err error) {
		if seq != s.rightLoadSeq || id != s.selected {
			return
		}
		s.rightBusy = false
		if err != nil {
			s.rightErr = friendlyError(err)
			return
		}
		apply()
	})
}

func (s *Session) parentFolder() {
	if s.filesPath == "" {
		return
	}
	s.loadFiles(s.filesPath[:max(0, strings.LastIndex(s.filesPath, "/"))])
}

func (s *Session) closeFilePreview() {
	s.fileSelected, s.file = "", proto.WorkspaceFile{}
	s.treeView = fileView{}
	// A file opened directly from a tool result may have bypassed the tree.
	if s.filesEntries == nil {
		s.loadFiles(s.filesPath)
	}
}

// loadFiles lists a directory of the selected thread's checkout.
func (s *Session) loadFiles(path string) {
	id := s.selected
	var entries []proto.WorkspaceEntry
	s.loadPanel(id, func(ctx context.Context, c *client.Client) error {
		var err error
		entries, err = c.Files(ctx, id, path)
		return err
	}, func() {
		s.filesPath, s.filesEntries = path, entries
		s.fileSelected, s.file = "", proto.WorkspaceFile{}
		s.treeView = fileView{}
	})
}

// openFile reads one file into the right panel's viewer.
func (s *Session) openFile(path string) {
	id := s.selected
	var file proto.WorkspaceFile
	s.loadPanel(id, func(ctx context.Context, c *client.Client) error {
		var err error
		file, err = c.File(ctx, id, path)
		return err
	}, func() {
		s.fileSelected, s.file = path, file
		s.treeView = fileView{}
	})
}

// uploadURL is where an attachment's image can be read.
func (s *Session) uploadURL(id string) string {
	c := s.client()
	if c == nil {
		return ""
	}
	return c.UploadURL(id)
}

// rawFileURL is where the panel loads an image or opens one outside the
// app.
func (s *Session) rawFileURL(path string) string {
	c := s.client()
	if c == nil {
		return ""
	}
	return c.RawFileURL(s.selected, path)
}

// loadGraph reads the repository's commits for the graph surface.
func (s *Session) loadGraph(id string) {
	var commits []proto.GraphCommit
	s.loadPanel(id, func(ctx context.Context, c *client.Client) error {
		var err error
		commits, err = c.Graph(ctx, id)
		return err
	}, func() {
		s.graph = commits
	})
}

// loadPullRequest reads the branch's open pull request.
func (s *Session) loadPullRequest(id string) {
	var pr proto.PullRequest
	var detail string
	s.loadPanel(id, func(ctx context.Context, c *client.Client) error {
		var err error
		pr, detail, err = c.PullRequest(ctx, id)
		return err
	}, func() {
		s.pullRequest, s.prDetail = pr, detail
	})
}

// loadWorkingDiff reads the checkout's changes against HEAD.
func (s *Session) loadWorkingDiff(threadID string) {
	s.call(func(ctx context.Context, c *client.Client) error {
		diff, err := c.WorkingDiff(ctx, threadID)
		if err != nil {
			return err
		}
		patches, _ := editor.ParsePatch(diff.Patch)
		s.post(func() {
			if s.selected != threadID {
				return
			}
			s.workingDiff = diff.Patch
			s.workingFiles = diff.Files
			s.workingPatches = patches
			if s.surface == "diff" {
				s.rightErr = ""
			}
		})
		return nil
	}, func(err error) {
		if err != nil && s.selected == threadID && s.surface == "diff" {
			s.rightErr = friendlyError(err)
		}
	})
}

// stagePath stages or discards one changed path.
func (s *Session) stagePath(path string, stage bool) {
	id := s.selected
	if id == "" {
		return
	}
	s.call(func(ctx context.Context, c *client.Client) error {
		var err error
		if stage {
			err = c.StageFiles(ctx, id, []string{path})
		} else {
			err = c.DiscardFiles(ctx, id, []string{path})
		}
		return err
	}, func(err error) {
		if id != s.selected {
			return
		}
		if err != nil {
			s.rightErr = friendlyError(err)
			return
		}
		if !stage {
			s.checkoutChanged()
		}
		s.loadWorkingDiff(id)
		s.loadDetail(id)
	})
}

// discardWorkingFiles takes the thread's working changes back, file by
// file, the way the Changes surface discards them.
func (s *Session) discardWorkingFiles() {
	id := s.selected
	if id == "" {
		return
	}
	paths := make([]string, 0, len(s.workingFiles))
	for _, file := range s.workingFiles {
		paths = append(paths, file.Path)
	}
	s.call(func(ctx context.Context, c *client.Client) error {
		return c.DiscardFiles(ctx, id, paths)
	}, func(err error) {
		if id != s.selected {
			return
		}
		if err != nil {
			s.rightErr = friendlyError(err)
			return
		}
		s.checkoutChanged()
		s.loadWorkingDiff(id)
		s.loadDetail(id)
	})
}
