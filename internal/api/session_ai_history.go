package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"sync"
	"time"

	"github.com/pkg/sftp"
)

// WindowStart is a JSONL source boundary, including when the window is empty.
// Before can advance through raw records without producing any prose.
type aiTranscriptSnapshot struct {
	Messages       []aiTranscriptMessage
	Path           string
	State          aiTurnState
	Generation     string
	WindowStart    int64
	Before         string
	HasMore        bool
	CatchingUp     bool
	sourceSize     int64
	sourceModified int64
}

var errAIHistoryReset = errors.New("AI 会话历史来源或版本已变化，请重新同步")

// Restarting the service deliberately changes the generation. SFTP v3 has no
// inode/ctime with which to prove that a same-head file survived a restart.
var aiHistoryProcessEpoch = aiHistoryRandomID()

const (
	aiHistoryChunkBytes     = 256 << 10
	aiHistoryAnchorBytes    = 4096
	aiHistoryAppendMessages = 200
	aiHistoryCursorLimit    = 256
	aiHistoryFragmentBudget = 64 << 20
	aiHistoryReadTime       = 1500 * time.Millisecond
)

type aiHistoryAnchor struct {
	offset int64
	size   int
	hash   [32]byte
}

type aiHistoryVersion struct {
	generation string
	size       int64
	modified   int64
	anchors    []aiHistoryAnchor
}

// Source identities outlive a particular terminal cache or SFTP connection.
// SFTP v3 does not expose inode/ctime: retained content anchors distinguish an
// observed replacement from append, while the first record gives a stable cold
// identity. An unobserved byte-identical replacement cannot be distinguished.
var aiHistoryVersions = struct {
	sync.Mutex
	items map[string]aiHistoryVersion
}{items: make(map[string]aiHistoryVersion)}

var aiHistorySourceLocks sync.Map

type aiHistoryPage struct {
	source         string
	generation     string
	size           int64
	anchors        []aiHistoryAnchor
	boundary       int64
	scan           int64
	fragment       []byte
	seenIDs        map[string]bool
	checkedThrough int64
	checkPending   []byte
	created        time.Time
}

// Cursors contain no client-controlled path or byte range. Keeping the pending
// reverse-line fragment here also lets an empty page progress through a record
// larger than a single read budget. Expired/restarted cursors reset safely.
var aiHistoryPages = struct {
	sync.Mutex
	items map[string]aiHistoryPage
}{items: make(map[string]aiHistoryPage)}

type aiHistoryBudget struct {
	remaining int64
	deadline  time.Time
}

func newAIHistoryBudget(limit int64) *aiHistoryBudget {
	return &aiHistoryBudget{remaining: limit, deadline: time.Now().Add(aiHistoryReadTime)}
}

func (budget *aiHistoryBudget) available(ctx context.Context) bool {
	return ctx.Err() == nil && budget.remaining > 0 && time.Now().Before(budget.deadline)
}

func aiHistoryDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func aiHistoryRandomID() string {
	var data [24]byte
	if _, err := rand.Read(data[:]); err != nil {
		return aiHistoryDigest([]byte(fmt.Sprint(time.Now().UnixNano())))
	}
	return hex.EncodeToString(data[:])
}

func aiHistoryReadAt(file *sftp.File, offset int64, size int) ([]byte, error) {
	data := make([]byte, size)
	n, err := file.ReadAt(data, offset)
	if err != nil && err != io.EOF {
		return nil, err
	}
	if n != size {
		return nil, io.ErrUnexpectedEOF
	}
	return data, nil
}

func aiHistoryAnchors(file *sftp.File, size int64) ([]aiHistoryAnchor, error) {
	length := min(int64(aiHistoryAnchorBytes), size)
	if length == 0 {
		return nil, nil
	}
	positions := []int64{0}
	if size > length {
		positions = append(positions, (size-length)/2, size-length)
	}
	anchors := make([]aiHistoryAnchor, 0, len(positions))
	for _, offset := range positions {
		data, err := aiHistoryReadAt(file, offset, int(length))
		if err != nil {
			return nil, err
		}
		anchors = append(anchors, aiHistoryAnchor{offset: offset, size: len(data), hash: sha256.Sum256(data)})
	}
	return anchors, nil
}

func aiHistoryCheckAnchors(file *sftp.File, size int64, anchors []aiHistoryAnchor) bool {
	for _, anchor := range anchors {
		if anchor.offset < 0 || anchor.offset+int64(anchor.size) > size {
			return false
		}
		data, err := aiHistoryReadAt(file, anchor.offset, anchor.size)
		if err != nil || sha256.Sum256(data) != anchor.hash {
			return false
		}
	}
	return true
}

func aiHistorySourceKey(name, cli string, scope ...string) string {
	binding := ""
	if len(scope) > 0 {
		binding = scope[0]
	}
	return aiHistoryDigest([]byte(binding + "\x00" + name + "\x00" + cli))
}

func aiHistoryIdentity(file *sftp.File, name, cli string, scope ...string) (string, aiHistoryVersion, error) {
	source := aiHistorySourceKey(name, cli, scope...)
	value, _ := aiHistorySourceLocks.LoadOrStore(source, &sync.Mutex{})
	sourceLock := value.(*sync.Mutex)
	sourceLock.Lock()
	defer sourceLock.Unlock()
	// Stat under the source lock: an older observation waiting behind a newer
	// refresh must not mistake that newer append watermark for truncation.
	info, err := file.Stat()
	if err != nil {
		return "", aiHistoryVersion{}, err
	}
	size := info.Size()
	// Hash a complete first record, never a growing prefix of a small file.
	// A very large first record uses a fixed prefix, with later overwrite checks
	// supplied by the retained anchors.
	head, err := aiHistoryReadAt(file, 0, int(min(size, int64(aiHistoryAnchorBytes))))
	if err != nil {
		return "", aiHistoryVersion{}, err
	}
	if index := bytes.IndexByte(head, '\n'); index >= 0 {
		head = head[:index+1]
	}
	base := aiHistoryDigest(append([]byte(aiHistoryProcessEpoch+"\x00"+source+"\x00"), head...))
	aiHistoryVersions.Lock()
	previous, exists := aiHistoryVersions.items[source]
	aiHistoryVersions.Unlock()
	generation := base
	if exists {
		if size >= previous.size && aiHistoryCheckAnchors(file, size, previous.anchors) {
			generation = previous.generation
		} else {
			generation = aiHistoryDigest([]byte(base + "\x00" + previous.generation + "\x00" + aiHistoryRandomID()))
		}
	}
	anchors, err := aiHistoryAnchors(file, size)
	if err != nil {
		return "", aiHistoryVersion{}, err
	}
	version := aiHistoryVersion{generation: generation, size: size, modified: info.ModTime().UnixNano(), anchors: anchors}
	aiHistoryVersions.Lock()
	aiHistoryVersions.items[source] = version
	aiHistoryVersions.Unlock()
	return source, version, nil
}

func aiHistoryPageBytes(page aiHistoryPage) int {
	// Include a conservative allowance for source-ID strings/map buckets.
	return len(page.fragment) + len(page.checkPending) + 128*len(page.seenIDs)
}

func aiHistorySavePage(page aiHistoryPage) string {
	if page.boundary <= 0 {
		return ""
	}
	page.created = time.Now()
	id := aiHistoryRandomID()
	aiHistoryPages.Lock()
	defer aiHistoryPages.Unlock()
	fragmentBytes := 0
	for key, item := range aiHistoryPages.items {
		if time.Since(item.created) > 30*time.Minute {
			delete(aiHistoryPages.items, key)
			continue
		}
		if time.Since(item.created) < 25*time.Minute && item.source == page.source && item.generation == page.generation && item.boundary == page.boundary && item.scan == page.scan && item.size == page.size && item.checkedThrough == page.checkedThrough && len(item.checkPending) == len(page.checkPending) && len(item.fragment) == len(page.fragment) && len(item.seenIDs) == len(page.seenIDs) {
			return key
		}
		fragmentBytes += aiHistoryPageBytes(item)
	}
	for len(aiHistoryPages.items) >= aiHistoryCursorLimit || fragmentBytes+aiHistoryPageBytes(page) > aiHistoryFragmentBudget {
		oldestKey := ""
		var oldest time.Time
		for key, item := range aiHistoryPages.items {
			if oldestKey == "" || item.created.Before(oldest) {
				oldestKey, oldest = key, item.created
			}
		}
		if oldestKey == "" {
			return "" // The scanner rejects a single over-budget fragment.
		}
		fragmentBytes -= aiHistoryPageBytes(aiHistoryPages.items[oldestKey])
		delete(aiHistoryPages.items, oldestKey)
	}
	aiHistoryPages.items[id] = page
	return id
}

func aiHistoryRefreshCursor(before string, fallback aiHistoryPage) string {
	aiHistoryPages.Lock()
	page, ok := aiHistoryPages.items[before]
	aiHistoryPages.Unlock()
	if ok && page.source == fallback.source && page.generation == fallback.generation && page.boundary == fallback.boundary {
		if time.Since(page.created) < 25*time.Minute {
			return before
		}
		return aiHistorySavePage(page)
	}
	return aiHistorySavePage(fallback)
}

func aiHistoryPageForBoundary(source string, version aiHistoryVersion, boundary int64) aiHistoryPage {
	return aiHistoryPage{source: source, generation: version.generation, size: version.size,
		anchors: version.anchors, boundary: boundary, scan: boundary, checkedThrough: boundary}
}

func aiTranscriptSnapshotForCached(cached cachedAITranscript) aiTranscriptSnapshot {
	return aiTranscriptSnapshot{Messages: cached.messages, Path: cached.path, State: cached.state,
		Generation: cached.generation, WindowStart: cached.windowStart, Before: cached.before,
		HasMore: cached.windowStart > 0, CatchingUp: cached.catchingUp,
		sourceSize: cached.size, sourceModified: cached.modified}
}

// readAITranscriptHistory only accepts a path already established by the caller's
// current foreground probe. The opaque cursor can never select another file.
func readAITranscriptHistory(ctx context.Context, client *sftp.Client, name, cli, before string, scope ...string) (aiTranscriptSnapshot, error) {
	budget := newAIHistoryBudget(aiTranscriptColdStateScanBytes - 12*aiHistoryAnchorBytes)
	if err := ctx.Err(); err != nil {
		return aiTranscriptSnapshot{}, err
	}
	aiHistoryPages.Lock()
	page, ok := aiHistoryPages.items[before]
	aiHistoryPages.Unlock()
	if !ok || time.Since(page.created) > 30*time.Minute || page.source != aiHistorySourceKey(name, cli, scope...) {
		return aiTranscriptSnapshot{}, errAIHistoryReset
	}
	file, err := client.Open(name)
	if err != nil {
		return aiTranscriptSnapshot{}, err
	}
	defer file.Close()
	_, version, err := aiHistoryIdentity(file, name, cli, scope...)
	if err != nil {
		return aiTranscriptSnapshot{}, err
	}
	if page.generation != version.generation || version.size < page.size || !aiHistoryCheckAnchors(file, version.size, page.anchors) {
		return aiTranscriptSnapshot{}, errAIHistoryReset
	}
	page, caughtUp, err := checkAIHistoryAppends(ctx, file, cli, page, version.size, budget)
	if err != nil {
		return aiTranscriptSnapshot{}, err
	}
	page.size, page.anchors = version.size, version.anchors
	if !caughtUp {
		return aiTranscriptSnapshot{Path: name, Generation: version.generation, WindowStart: page.boundary,
			Before: aiHistorySavePage(page), HasMore: page.boundary > 0, CatchingUp: true}, nil
	}
	read, next, err := scanAITranscriptBackwards(ctx, file, cli, page, budget)
	if err != nil {
		return aiTranscriptSnapshot{}, err
	}
	return aiTranscriptSnapshot{Messages: read.messages, Path: name, State: read.state, Generation: version.generation,
		WindowStart: next.boundary, Before: aiHistorySavePage(next), HasMore: next.boundary > 0}, nil
}

// Check the suffix written since this cursor last observed a complete newline.
// An older page must not revive a provisional value replaced by a new tool_use
// or final value after the cursor was issued. Only this requested cursor grows;
// no per-source tombstone table or copies across all outstanding cursors exist.
func checkAIHistoryAppends(ctx context.Context, file *sftp.File, cli string, page aiHistoryPage, size int64, budget *aiHistoryBudget) (aiHistoryPage, bool, error) {
	seen := make(map[string]bool, len(page.seenIDs))
	for id := range page.seenIDs {
		seen[id] = true
	}
	pending := append([]byte(nil), page.checkPending...)
	position := page.checkedThrough + int64(len(pending))
	for budget.available(ctx) {
		if index := bytes.IndexByte(pending, '\n'); index >= 0 {
			var parsed map[string]any
			if json.Unmarshal(pending[:index], &parsed) == nil {
				if cli == "claude" && aiTranscriptClaudeProgress(parsed) && stringValue(parsed["uuid"]) != "" {
					seen["claude:"+stringValue(parsed["uuid"])] = true
				}
				for _, message := range parseAITranscriptRecord(parsed, cli, page.checkedThrough) {
					if message.ID != "" {
						seen[message.ID] = true
					}
				}
			}
			page.checkedThrough += int64(index + 1)
			pending = pending[index+1:]
			continue
		}
		if position >= size {
			break
		}
		length := min(int64(aiHistoryChunkBytes), size-position, budget.remaining)
		chunk, err := aiHistoryReadAt(file, position, int(length))
		if err != nil {
			return page, false, err
		}
		pending = append(pending, chunk...)
		position += length
		budget.remaining -= length
	}
	if err := ctx.Err(); err != nil {
		return page, false, err
	}
	page.seenIDs = seen
	page.checkPending = append([]byte(nil), pending...)
	if aiHistoryPageBytes(page) > aiHistoryFragmentBudget {
		return page, false, errors.New("会话历史游标状态超过 64 MiB 缓存预算")
	}
	return page, position >= size && bytes.IndexByte(pending, '\n') < 0, nil
}

// scanAITranscriptBackwards scans each byte once per page; only an unfinished
// record crosses into the next cursor. No line-size scanner limit is involved.
func scanAITranscriptBackwards(ctx context.Context, file *sftp.File, cli string, page aiHistoryPage, budget *aiHistoryBudget) (aiTranscriptRead, aiHistoryPage, error) {
	read := aiTranscriptRead{consumed: page.boundary, windowStart: page.boundary}
	data := page.fragment
	position, boundary := page.scan, page.boundary
	sawDone := false
	seenIDs := make(map[string]bool, len(page.seenIDs))
	for id := range page.seenIDs {
		seenIDs[id] = true
	}
	for budget.available(ctx) {
		if len(data) > 0 {
			// data ends at a complete record boundary (a newline).
			right := len(data)
			for right > 0 {
				left := bytes.LastIndexByte(data[:right-1], '\n') + 1
				if left == 0 && position > 0 {
					break
				}
				offset := position + int64(left)
				record := data[left : right-1]
				var parsed map[string]any
				if json.Unmarshal(record, &parsed) == nil {
					messages := parseAITranscriptRecord(parsed, cli, offset)
					if cli == "claude" && aiTranscriptClaudeProgress(parsed) && stringValue(parsed["uuid"]) != "" {
						seenIDs["claude:"+stringValue(parsed["uuid"])] = true
					}
					// Reverse accumulation is reversed once below. Track source IDs
					// across pages so an older value cannot revive a newer tombstone.
					for index := len(messages) - 1; index >= 0; index-- {
						message := messages[index]
						if message.ID != "" && seenIDs[message.ID] {
							continue
						}
						if message.ID != "" {
							seenIDs[message.ID] = true
						}
						read.messages = append(read.messages, message)
					}
					if cli == "agy" && stringValue(parsed["type"]) == "CHECKPOINT" && stringValue(parsed["status"]) != "RUNNING" {
						sawDone = true
					}
					if read.state == aiTurnUnknown {
						if cli == "agy" && sawDone && agyIsCompactCommand(parsed) {
							read.state = aiTurnIdle
						} else {
							read.state = aiTurnStateForRecord(parsed, cli)
							read.compacting = cli == "agy" && read.state == aiTurnRunning && agyIsCompactCommand(parsed)
						}
					}
				}
				right, boundary = left, offset
				if len(read.messages) >= aiTranscriptLimitLines || !budget.available(ctx) {
					// Unprocessed bytes in this chunk remain before a real source
					// boundary and are available to the next page.
					data = nil
					position = boundary
					goto finished
				}
			}
			data = data[:right]
		}
		if position == 0 {
			boundary = 0
			break
		}
		length := min(int64(aiHistoryChunkBytes), position, budget.remaining)
		start := position - length
		chunk, err := aiHistoryReadAt(file, start, int(length))
		if err != nil {
			return read, page, err
		}
		budget.remaining -= length
		joined := make([]byte, 0, len(chunk)+len(data))
		joined = append(joined, chunk...)
		data = append(joined, data...)
		position = start
	}
finished:
	if err := ctx.Err(); err != nil {
		return read, page, err
	}
	for left, right := 0, len(read.messages)-1; left < right; left, right = left+1, right-1 {
		read.messages[left], read.messages[right] = read.messages[right], read.messages[left]
	}
	read.messages = mergeAITranscriptMessages(nil, read.messages)
	read.windowStart = boundary
	page.boundary, page.scan = boundary, position
	page.seenIDs = seenIDs
	if len(data)+len(page.checkPending)+128*len(seenIDs) > aiHistoryFragmentBudget {
		return read, page, errors.New("会话历史游标状态超过 64 MiB 缓存预算")
	}
	page.fragment = append([]byte(nil), data...)
	return read, page, nil
}

func readAITranscriptTailContext(ctx context.Context, client *sftp.Client, name, cli string, limit int64, scope ...string) (aiTranscriptRead, error) {
	budget := newAIHistoryBudget(max(limit, int64(aiHistoryChunkBytes)))
	// Reserve the fixed validation I/O inside the total byte allowance.
	budget.remaining = max(int64(0), budget.remaining-8*aiHistoryAnchorBytes)
	if err := ctx.Err(); err != nil {
		return aiTranscriptRead{}, err
	}
	file, err := client.Open(name)
	if err != nil {
		return aiTranscriptRead{}, err
	}
	defer file.Close()
	source, version, err := aiHistoryIdentity(file, name, cli, scope...)
	if err != nil {
		return aiTranscriptRead{}, err
	}
	end := version.size
	foundBoundary := end == 0
	var trailing []byte
	for end > 0 && budget.available(ctx) {
		length := min(int64(aiHistoryChunkBytes), end, budget.remaining)
		chunk, readErr := aiHistoryReadAt(file, end-length, int(length))
		if readErr != nil {
			return aiTranscriptRead{}, readErr
		}
		budget.remaining -= length
		if index := bytes.LastIndexByte(chunk, '\n'); index >= 0 {
			foundBoundary = true
			end = end - length + int64(index+1)
			trailing = append([]byte(nil), chunk[:index+1]...)
			break
		}
		end -= length
	}
	if !foundBoundary {
		if err := ctx.Err(); err != nil {
			return aiTranscriptRead{}, err
		}
		// A partial EOF record may itself exceed the reverse budget. There is
		// no safe line boundary inside it; resume bounded forward catchup from
		// zero instead of acknowledging an arbitrary middle-of-record offset.
		return aiTranscriptRead{size: version.size, modified: version.modified,
			generation: version.generation, catchingUp: version.size > 0}, nil
	}
	page := aiHistoryPageForBoundary(source, version, end)
	page.scan = end - int64(len(trailing))
	page.fragment = trailing
	read, next, err := scanAITranscriptBackwards(ctx, file, cli, page, budget)
	if err != nil {
		return read, err
	}
	read.size, read.modified, read.consumed = version.size, version.modified, end
	read.generation, read.before = version.generation, aiHistorySavePage(next)
	// Unread raw data is represented by Before, even for an empty prose page.
	read.catchingUp = end == 0 && version.size > 0
	return read, nil
}

func refreshAITranscriptBounded(ctx context.Context, client *sftp.Client, cached cachedAITranscript, cli string) (cachedAITranscript, error) {
	budget := newAIHistoryBudget(aiTranscriptLimitBytes - 8*aiHistoryAnchorBytes)
	if err := ctx.Err(); err != nil {
		return cached, err
	}
	file, err := client.Open(cached.path)
	if err != nil {
		return cached, err
	}
	defer file.Close()
	source, version, err := aiHistoryIdentity(file, cached.path, cli, cached.scope)
	if err != nil {
		return cached, err
	}
	if (cached.generation != "" && cached.generation != version.generation) || version.size < cached.size {
		tail, readErr := readAITranscriptTailContext(ctx, client, cached.path, cli, aiTranscriptColdStateScanBytes, cached.scope)
		if readErr != nil {
			return cached, readErr
		}
		return cachedAITranscript{path: cached.path, scope: cached.scope, size: tail.size, consumed: tail.consumed, modified: tail.modified,
			checked: time.Now(), resolved: time.Now(), messages: tail.messages, state: tail.state, compacting: tail.compacting,
			generation: tail.generation, windowStart: tail.windowStart, before: tail.before, catchingUp: tail.catchingUp}, nil
	}
	cached.generation = version.generation
	pending := append([]byte(nil), cached.pending...)
	position := cached.consumed + int64(len(pending))
	added := make([]aiTranscriptMessage, 0, aiHistoryAppendMessages)
	for budget.available(ctx) {
		if index := bytes.IndexByte(pending, '\n'); index >= 0 {
			var parsed map[string]any
			if json.Unmarshal(pending[:index], &parsed) == nil {
				if cli == "claude" && aiTranscriptClaudeProgress(parsed) && stringValue(parsed["uuid"]) != "" {
					id := "claude:" + stringValue(parsed["uuid"])
					cached.messages = removeAITranscriptMessage(cached.messages, id)
					added = removeAITranscriptMessage(added, id)
				}
				added = append(added, parseAITranscriptRecord(parsed, cli, cached.consumed)...)
				state, compacting := aiTurnStep(parsed, cli, cached.compacting)
				cached.compacting = compacting
				if state != aiTurnUnknown {
					cached.state = state
				}
			}
			cached.consumed += int64(index + 1)
			pending = pending[index+1:]
			if len(added) >= aiHistoryAppendMessages {
				break
			}
			continue
		}
		if position >= version.size {
			break
		}
		length := min(int64(aiHistoryChunkBytes), version.size-position, budget.remaining)
		chunk, readErr := aiHistoryReadAt(file, position, int(length))
		if readErr != nil {
			return cached, readErr
		}
		pending = append(pending, chunk...)
		position += length
		budget.remaining -= length
	}
	if err := ctx.Err(); err != nil {
		return cached, err
	}
	cached.messages = mergeAITranscriptMessages(cached.messages, added)
	if len(cached.messages) > aiTranscriptLimitLines {
		cached.messages = cached.messages[len(cached.messages)-aiTranscriptLimitLines:]
		cached.windowStart = cached.messages[0].SourceOffset
	}
	cached.pending = append([]byte(nil), pending...)
	cached.size, cached.modified, cached.checked = version.size, version.modified, time.Now()
	cached.catchingUp = position < version.size || bytes.IndexByte(pending, '\n') >= 0
	if cached.windowStart > 0 {
		cached.before = aiHistoryRefreshCursor(cached.before, aiHistoryPageForBoundary(source, version, cached.windowStart))
	} else {
		cached.before = ""
	}
	return cached, nil
}

func removeAITranscriptMessage(messages []aiTranscriptMessage, id string) []aiTranscriptMessage {
	result := make([]aiTranscriptMessage, 0, len(messages))
	for _, message := range messages {
		if message.ID != id {
			result = append(result, message)
		}
	}
	return result
}

func mergeAITranscriptMessages(previous, added []aiTranscriptMessage) []aiTranscriptMessage {
	result := make([]aiTranscriptMessage, 0, len(previous)+len(added))
	positions := make(map[string]int, len(previous)+len(added))
	for _, messages := range [][]aiTranscriptMessage{previous, added} {
		for _, message := range messages {
			if index, ok := positions[message.ID]; ok && message.ID != "" {
				result[index] = message // The newest source value wins.
				continue
			}
			positions[message.ID] = len(result)
			result = append(result, message)
		}
	}
	sort.SliceStable(result, func(left, right int) bool {
		return result[left].SourceOffset < result[right].SourceOffset
	})
	return result
}
