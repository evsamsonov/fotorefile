package scan

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/evsamsonov/fotorefile/internal/hash"
	"github.com/evsamsonov/fotorefile/internal/media"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

type workResult struct {
	record   storage.FileRecord
	kind     media.Kind
	size     int64
	source   media.Source
	reliable bool
	readErr  error
	path     string
}

// processOne processes a single file. A panic from a third-party parser or a
// provider is recovered at this boundary so it becomes a read error for that
// file instead of killing the worker goroutine and aborting the scan.
func processOne(ctx context.Context, provider media.Provider, sourceID int64, item mediaItem) (res workResult) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		slog.Debug("Recovered from panic during file processing",
			slog.String("path", item.relPath),
			slog.Any("panic", r),
			slog.String("stack", string(debug.Stack())),
		)
		res = panicWorkResult(sourceID, item, r)
	}()

	res = workResult{
		kind: item.kind,
		size: item.size,
		path: item.relPath,
	}

	var (
		meta media.Metadata
		ok   bool
		err  error
	)
	// Sidecars have no independent media stream; skip Provider.Extract so
	// DetermineTakenAt does not mis-attribute a date as SourceEXIF.
	if item.kind != media.KindSidecar {
		meta, ok, err = provider.Extract(ctx, item.absPath)
		if err != nil {
			res.readErr = err
			ok = false
		}
	}

	taken := media.DetermineTakenAt(item.kind, item.relPath, meta, ok, item.mtime)

	partial, herr := hash.PartialHash(item.absPath)
	if herr != nil {
		slog.Warn("Partial hash failed", slog.String("path", item.relPath), slog.Any("error", herr))
		if res.readErr == nil {
			res.readErr = herr
		}
	}

	res.source = taken.Source
	res.reliable = taken.Reliable
	res.record = storage.FileRecord{
		SourceID:      sourceID,
		RelPath:       item.relPath,
		Size:          item.size,
		Mtime:         item.mtime,
		Kind:          string(item.kind),
		TakenAt:       taken.Time,
		TakenAtSource: string(taken.Source),
		Reliable:      taken.Reliable,
		PartialHash:   partial,
	}
	return res
}

// panicWorkResult records a panicking file the same way as an unreadable one:
// an mtime-based, unreliable fallback plus a read error, so it still appears
// in the scan report and plan.
func panicWorkResult(sourceID int64, item mediaItem, recovered any) workResult {
	taken := media.DetermineTakenAt(item.kind, "", media.Metadata{}, false, item.mtime)
	return workResult{
		record: storage.FileRecord{
			SourceID:      sourceID,
			RelPath:       item.relPath,
			Size:          item.size,
			Mtime:         item.mtime,
			Kind:          string(item.kind),
			TakenAt:       taken.Time,
			TakenAtSource: string(taken.Source),
			Reliable:      taken.Reliable,
		},
		kind:     item.kind,
		size:     item.size,
		source:   taken.Source,
		reliable: taken.Reliable,
		readErr:  fmt.Errorf("panic processing %q: %v", item.relPath, recovered),
		path:     item.relPath,
	}
}

func fileUnchanged(diskSize int64, diskMtime time.Time, entry storage.FileIndexEntry) bool {
	if diskSize != entry.Size {
		return false
	}
	delta := diskMtime.Sub(entry.Mtime)
	if delta < 0 {
		delta = -delta
	}
	return delta <= mtimeTolerance
}

func recordSkippedStats(report *Report, item mediaItem, entry storage.FileIndexEntry) {
	st := report.ByKind[item.kind]
	st.Count++
	st.Bytes += item.size
	report.ByKind[item.kind] = st

	src := media.Source(entry.TakenAtSource)
	if src == "" {
		return
	}
	ss := report.BySource[src]
	ss.Count++
	if !entry.Reliable {
		ss.Unreliable++
	}
	report.BySource[src] = ss
}

func applyWorkResult(prog *progress, report *Report, res workResult) {
	delta := int64(0)
	if res.readErr != nil {
		delta = 1
		report.ReadErrors++
		slog.Warn("File read/metadata error", slog.String("path", res.path), slog.Any("error", res.readErr))
		if len(report.ReadErrorSamples) < maxReadErrorSamples {
			report.ReadErrorSamples = append(report.ReadErrorSamples, res.path)
		}
	}
	prog.fileDone(res.path, delta)

	st := report.ByKind[res.kind]
	st.Count++
	st.Bytes += res.size
	report.ByKind[res.kind] = st

	ss := report.BySource[res.source]
	ss.Count++
	if !res.reliable {
		ss.Unreliable++
	}
	report.BySource[res.source] = ss
}

func drainWorkResults(results <-chan workResult) {
	for range results {
		continue // discard so blocked workers can finish
	}
}
