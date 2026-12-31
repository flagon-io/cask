// Package processing publishes verified imports into a confined root.
package processing

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/pkg/medianame"
)

// Source captures the pinned input identity. Restoring requires the original input and destination.
type Movie struct {
	Set            *MovieSet
	copyModified   *int64
	Archive        *ArchiveVideo
	ReviewedSource *Receipt
	// A new transfer for a missing video requires separate authorization.
	ReacquireFolder             uint64
	ApprovedSource              *Receipt
	AutoExtension               bool
	NormalizeRelease            bool
	ChangeReady                 func(ExtensionSwap) bool
	LinkedSeries                bool
	LinkedMovie                 bool
	MovieFolderInode            *uint64
	PrepareExchange             func(current, next Receipt) bool
	MovieEdition                string
	AssignedEdition             bool
	FilenameTemplate            string
	StageReady                  func(Receipt) error
	StageID                     string
	StageSource                 *Receipt
	KeepSubtitles               bool
	BeforePublish               func() bool
	MaxOutputBytes              uint64
	Encoder                     string
	Report                      func(Progress)
	ReserveBytes                uint64
	Backup                      *Receipt
	VerifiedQuality             string
	PreviousQuality             string
	RequiredAudioLanguages      string
	Source, Restore             *Receipt
	Previous                    *Receipt
	Receipt                     *Receipt
	Season, Episode, EpisodeEnd int
	Title, Year, Path           string
	TMDBID                      int
	Size                        int64
	Transcode                   bool
	ReuseStreams                bool
	Shared                      bool
}

func (m Movie) cleanTitle() string {
	var name strings.Builder
	for _, r := range m.Title {
		if name.Len() >= 120 {
			break
		}
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			r = ' '
		}
		name.WriteRune(r)
	}
	return strings.Trim(strings.Join(strings.Fields(name.String()), " "), " .")
}
func (m Movie) name() string {
	title := m.cleanTitle()
	return fmt.Sprintf("%s (%s) {tmdb-%d}", title, m.Year, m.TMDBID)
}

var ErrLink = errors.New("hardlink unavailable")
var ErrLinkDenied = errors.New("hardlink permission denied")
var ErrExists = errors.New("destination exists")
var ErrSource = errors.New("invalid or incomplete source")
var ErrOutput = errors.New("library write failed")
var ErrSpace = errors.New("insufficient free space for copy")
var ErrSubtitleCopy = errors.New("could not verify copied subtitles")
var ErrOutputLimit = errors.New("converted output exceeded size limit")
var ErrConversionCheck = errors.New("converted streams could not be verified")
var ErrEncode = errors.New("video conversion failed")

// Import never removes a download. Publish only a complete, synced output via
// a same-directory no-replace link. Unsupported filesystems fail closed.
func Import(ctx context.Context, downloads, library string, m Movie) error {
	return importVideo(ctx, downloads, library, m, "", "")
}

func importVideo(ctx context.Context, downloads, library string, m Movie, stage, suffix string) error {
	if m.ReacquireFolder != 0 && (m.Restore == nil || m.VerifiedQuality == "" || m.BeforePublish == nil || m.Restore.VacantFolder(library) != m.ReacquireFolder) {
		return ErrChanged
	}
	if m.LinkedMovie && (m.BeforePublish == nil || m.StageID == "" && (m.Previous == nil && m.Restore == nil || m.PrepareExchange == nil || m.MovieFolderInode == nil)) {
		return ErrSource
	}
	if m.LinkedSeries && (m.Episode == 0 || m.BeforePublish == nil) {
		return ErrSource
	}
	videoPath := m.Path
	if a := m.Archive; a != nil {
		if m.StageID != "" || m.ReviewedSource != nil || m.VerifiedQuality == "" || !a.current() {
			return ErrSource
		}
		downloads, m.Path, m.Size = library, a.staged.Path, a.staged.Size
		videoPath = a.Member
		m.ReviewedSource = &a.staged
	}
	if m.Size <= 0 || m.TMDBID <= 0 || len(m.Year) != 4 || strings.Trim(m.Year, "0123456789") != "" || !filepath.IsLocal(m.Path) {
		return ErrSource
	}
	if m.MovieEdition != "" && suffix != "" {
		if !medianame.MoviePartEdition(filepath.ToSlash(videoPath), m.Title, m.Year, m.MovieEdition) {
			return ErrSource
		}
	} else if m.MovieEdition != "" && m.StageID == "" && !medianame.EditionPath(filepath.ToSlash(videoPath), m.Title, m.Year, m.MovieEdition) {
		// Only an explicitly assigned, fingerprinted source can lack
		// a cut label. The publication guard checks the same assignment again.
		if !m.AssignedEdition || !medianame.UnlabelledEdition(filepath.ToSlash(videoPath), m.Title, m.Year) || m.Archive != nil || m.ReviewedSource == nil || m.ReviewedSource.Sample == "" || m.ReviewedSource.Path != videoPath || m.BeforePublish == nil || m.VerifiedQuality == "" || m.Previous != nil || m.ReacquireFolder != 0 {
			return ErrSource
		}
	}
	ext := strings.ToLower(filepath.Ext(videoPath))
	format := map[string]string{".mkv": "matroska", ".mp4": "mov", ".m4v": "mov", ".webm": "matroska"}[ext]
	if format == "" {
		return ErrSource
	}
	if m.Shared {
		for _, folder := range []string{downloads, library} {
			info, err := os.Lstat(folder)
			if err != nil || !info.IsDir() {
				return ErrLink
			}
		}
	}
	src, err := os.OpenRoot(downloads)
	if err != nil {
		return ErrSource
	}
	defer src.Close()
	before, err := src.Lstat(m.Path)
	if err != nil || !before.Mode().IsRegular() || before.Size() != m.Size {
		return ErrSource
	}
	file, err := src.Open(m.Path)
	if err != nil {
		return ErrSource
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil || !os.SameFile(before, stat) {
		return ErrSource
	}
	input := receipt(m.Path, stat)
	if m.ReviewedSource != nil || m.Source != nil || m.Receipt != nil || m.StageID != "" {
		input.Sample, err = sampleFile(file, stat.Size())
		if err != nil {
			return ErrSource
		}
	}
	if m.ReviewedSource != nil && *m.ReviewedSource != input {
		return ErrSource
	}
	if m.StageID != "" {
		if !ident.ValidV7(m.StageID) || m.StageSource == nil || !m.Transcode || ext != ".mkv" || m.Previous != nil || m.Restore != nil || downloads != library || !m.StageSource.Identifies(input) || m.StageSource.Health(library) != "verified" {
			return ErrChanged
		}
	}
	source := input
	if m.Archive != nil {
		source = m.Archive.source
	}
	if m.Source != nil {
		if m.Restore != nil && m.ReacquireFolder == 0 && (!m.Source.Identifies(source) || source.Inode == 0) {
			return ErrSource
		}
		*m.Source = source
	} else if m.Restore != nil {
		return ErrSource
	}
	dst, err := os.OpenRoot(library)
	if err != nil {
		return ErrOutput
	}
	defer dst.Close()
	if m.Transcode {
		ext = ".mkv"
	}
	dir, name, err := m.destination()
	if err != nil {
		return err
	}
	if stage != "" {
		dir = stage
		name = m.DiscName(name, suffix)
	}
	originalName := name + ext
	if m.ReacquireFolder != 0 {
		originalName = filepath.Base(m.Restore.Path)
	}
	if m.Previous != nil {
		originalName = filepath.Base(m.Previous.Path)
	}
	var titleDir string
	if m.LinkedMovie {
		existing := m.Previous
		if m.Restore != nil {
			existing = m.Restore
		}
		if m.StageID != "" {
			existing = m.StageSource
		}
		if existing != nil && existing.LooseMovie() {
			if _, err := dst.Lstat(dir); !os.IsNotExist(err) {
				return ErrChanged
			}
			titleDir = dir
			dir = filepath.Dir(dir)
			if filepath.Join(dir, originalName) != existing.Path {
				return ErrChanged
			}
		}
	}
	dirMode, fileMode := os.FileMode(0755), os.FileMode(0644)
	if m.Shared {
		dirMode, fileMode = 0775, 0664
	}
	if m.ReserveBytes != 0 {
		if free := freeBytes(dst); free == nil || *free < m.ReserveBytes {
			return ErrSpace
		}
	}
	if m.VerifiedQuality != "" || (!m.Transcode && m.RequiredAudioLanguages != "") {
		probe, err := probeStreams(ctx, file, videoFormats)
		if m.RequiredAudioLanguages != "" && (err != nil || !hasAudioLanguages(probe.Streams, m.RequiredAudioLanguages)) {
			return ErrAudioLanguage
		}
		if m.VerifiedQuality != "" {
			if err != nil || m.Transcode && suffix == "" && m.ReacquireFolder == 0 && m.Archive == nil {
				return ErrQuality
			}
			video, err := classifyVideo(probe.Streams)
			if err != nil || video.Quality != m.VerifiedQuality {
				return ErrQuality
			}
			if (m.ReacquireFolder != 0 || m.Archive != nil) && !video.RecognizedAudio() {
				return ErrAudio
			}
			if m.Previous != nil {
				if err := checkReplacement(ctx, dst, *m.Previous, m.PreviousQuality, video); err != nil {
					return err
				}
			}
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return ErrSource
		}
	}
	if m.StageID != "" {
		if filepath.Join(dir, name+ext) != m.Path {
			return ErrChanged
		}
	} else if m.Restore != nil {
		if m.Previous != nil || m.Restore.Path != filepath.Join(dir, originalName) || m.Restore.Health(library) != "missing" {
			return ErrChanged
		}
		if m.ReacquireFolder != 0 {
			oldExt := filepath.Ext(originalName)
			if originalName != name+oldExt {
				// A reviewed release label describes the lost file only.
				stem, quality := medianame.ReleaseStem(strings.TrimSuffix(originalName, oldExt))
				if !m.NormalizeRelease || stem != name || quality != m.VerifiedQuality || input.Sample == "" {
					return ErrChanged
				}
			}
			if oldExt != ext {
				if m.ApprovedSource == nil || *m.ApprovedSource != source {
					return ErrExtension
				}
			} else if m.ApprovedSource != nil {
				return ErrChanged
			}
		}
	} else if m.LinkedMovie {
		for _, component := range []string{filepath.Dir(dir), dir} {
			if info, err := dst.Lstat(component); err != nil || !info.IsDir() {
				return ErrChanged
			}
		}
	} else if m.LinkedSeries {
		// A link grants access only to the existing series directory.
		// Create at most one season directory, never a missing title or root.
		parent := filepath.Dir(dir)
		for _, component := range []string{filepath.Dir(parent), parent} {
			if info, err := dst.Lstat(component); err != nil || !info.IsDir() {
				return ErrChanged
			}
		}
		if err := dst.Mkdir(dir, dirMode); err != nil && !os.IsExist(err) {
			return ErrOutput
		}
		if info, err := dst.Lstat(dir); err != nil || !info.IsDir() {
			return ErrChanged
		}
	} else if stage == "" && dst.MkdirAll(dir, dirMode) != nil {
		return ErrOutput
	}
	root, err := dst.OpenRoot(dir)
	if err != nil {
		return ErrOutput
	}
	defer root.Close()
	final := name + ext
	if m.StageID != "" {
		final = ".cask-" + m.StageID + ".previous"
	}
	if m.Previous != nil {
		if filepath.Join(dir, originalName) != m.Previous.Path || !m.Previous.matches(root, originalName) {
			return ErrChanged
		}
		if originalName == final && m.ApprovedSource != nil {
			return ErrChanged
		}
		if originalName != final {
			oldExt := filepath.Ext(originalName)
			if originalName != name+oldExt {
				stem, quality := medianame.ReleaseStem(strings.TrimSuffix(originalName, oldExt))
				if !m.NormalizeRelease || stem != name || quality != m.PreviousQuality || m.Previous.Sample == "" || input.Sample == "" {
					return ErrChanged
				}
			}
			if !VideoExtension(oldExt) || m.ChangeReady == nil || m.VerifiedQuality == "" || m.Backup == nil || m.BeforePublish == nil {
				return ErrChanged
			}
			if _, e := root.Lstat(final); !os.IsNotExist(e) {
				return ErrExists
			}
			if m.ApprovedSource != nil && *m.ApprovedSource != source || oldExt != ext && m.ApprovedSource == nil && (!m.AutoExtension || input.Sample == "") {
				return ErrExtension
			}
		}
	} else if _, err := root.Lstat(final); err == nil {
		return ErrExists
	} else if !os.IsNotExist(err) {
		return ErrOutput
	}
	if m.ReserveBytes != 0 {
		free := freeBytes(root)
		if free == nil || *free < m.ReserveBytes || (!m.Shared || m.Transcode) && *free-m.ReserveBytes < uint64(m.Size) {
			return ErrSpace
		}
	}
	sameFolder := func() bool {
		if m.ReacquireFolder != 0 && m.Restore.VacantFolder(library) != m.ReacquireFolder {
			return false
		}
		if titleDir != "" {
			// Another extension or a title folder can appear while the
			// catalog request is in flight. Restore needs a vacant stem.
			if _, err := dst.Lstat(titleDir); !os.IsNotExist(err) {
				return false
			}
			entry, err := looseEntry(dst, dir, name)
			if err != nil {
				return false
			}
			if m.Restore != nil {
				if entry != nil {
					return false
				}
			} else if entry == nil || entry.Name() != originalName {
				return false
			}
		}
		pinned, e := root.Stat(".")
		current, err := dst.Lstat(dir)
		return e == nil && err == nil && current.IsDir() && os.SameFile(pinned, current)
	}
	if m.ChangeReady != nil {
		save := m.ChangeReady
		m.ChangeReady = func(x ExtensionSwap) bool {
			return save(x) && ctx.Err() == nil && sameFolder() && m.Archive.current() && input.matches(src, m.Path)
		}
	}
	if !m.LinkedMovie && m.MovieFolderInode != nil {
		info, err := root.Stat(".")
		if err != nil {
			return ErrChanged
		}
		_, inode := identity(info)
		if m.Restore != nil && (inode == 0 || inode != *m.MovieFolderInode || m.Restore.VacantFolder(library) != inode) {
			return ErrChanged
		}
		*m.MovieFolderInode = inode
	}
	if m.LinkedMovie && m.StageID == "" {
		info, err := root.Stat(".")
		if err != nil {
			return ErrChanged
		}
		_, inode := identity(info)
		if inode == 0 || m.Restore != nil && *m.MovieFolderInode != inode {
			return ErrChanged
		}
		*m.MovieFolderInode = inode
		prepare := m.PrepareExchange
		m.PrepareExchange = func(current, next Receipt) bool {
			if !prepare(current, next) || ctx.Err() != nil || !sameFolder() {
				return false
			}
			// Recheck the download after the additional catalog round trip.
			return m.Archive.current() && input.matches(src, m.Path)
		}
	}
	guardPublication := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if m.BeforePublish != nil {
			if !m.BeforePublish() || ctx.Err() != nil {
				return context.Canceled
			}
			// The publication guard can perform network I/O. Verify the source
			// path still refers to the input opened before processing.
			current, err := src.Lstat(m.Path)
			if err != nil || !os.SameFile(before, current) || current.Size() != m.Size || !current.ModTime().Equal(before.ModTime()) {
				return ErrSource
			}
		}
		if !m.LinkedMovie && m.MovieFolderInode != nil && m.Restore != nil && m.Restore.VacantFolder(library) != *m.MovieFolderInode {
			return ErrChanged
		}
		if m.LinkedSeries || m.LinkedMovie || m.MovieFolderInode != nil || m.ReacquireFolder != 0 {
			// A folder can move while the catalog lookup or copy is running.
			if !sameFolder() {
				return ErrChanged
			}
		}
		if !m.Archive.current() {
			return ErrSource
		}
		if input.Sample != "" {
			if after, err := sampleFile(file, input.Size); err != nil || after != input.Sample {
				return ErrSource
			}
		}
		return nil
	}
	if m.Shared && !m.Transcode {
		if err := guardPublication(); err != nil {
			return err
		}
		current, err := file.Stat()
		if err != nil || current.Size() != m.Size || !current.ModTime().Equal(before.ModTime()) {
			return ErrSource
		}
		if m.Archive != nil && m.Archive.file.Chmod(fileMode) != nil {
			return ErrOutput
		}
		return m.publish(root, dir, final, input, func(name string) error { return hardlink(file, root, name) })
	}
	if !m.Transcode {
		if free := freeBytes(root); free != nil && *free < uint64(m.Size) {
			return ErrSpace
		}
	}
	id, err := ident.NewV7()
	if err != nil {
		return ErrOutput
	}
	temp := ".cask-" + id + ".partial"
	out, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_RDWR, fileMode)
	if errors.Is(err, syscall.ENOSPC) {
		return ErrSpace
	}
	if err != nil {
		return ErrOutput
	}
	defer root.Remove(temp)
	defer out.Close()
	ctx, cancel := context.WithTimeout(ctx, 12*time.Hour)
	defer cancel()
	if m.Transcode {
		source, err := probeStreams(ctx, file, videoFormats)
		if err != nil {
			return ErrEncode
		}
		if !hasAudioLanguages(source.Streams, m.RequiredAudioLanguages) {
			return ErrAudioLanguage
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return ErrSource
		}
		// An inherited seekable input descriptor supports MP4 files with trailing
		// metadata. Restrict demuxers and protocols to prevent network/file fetches.
		device, codecs := conversionCodecs(source.Streams, m.ReuseStreams, m.Encoder)
		if codecs == nil {
			return ErrEncode
		}
		args := []string{"-nostdin", "-v", "error", "-xerror"}
		args = append(args, device...)
		args = append(args, "-protocol_whitelist", "file", "-f", format, "-i", "/proc/self/fd/3", "-map", "0:V:0", "-map", "0:a?", "-map_metadata", "-1")
		if m.Report != nil {
			args = append(args, "-v", "quiet", "-nostats", "-progress", "pipe:2")
		}
		if m.KeepSubtitles {
			args = append(args, subtitleArgs(source.Streams)...)
		}
		args = append(args, codecs...)
		args = append(args, "-f", "matroska", "pipe:1")
		cmd := exec.CommandContext(ctx, "ffmpeg", args...)
		cmd.ExtraFiles = []*os.File{file}
		if m.Report != nil {
			cmd.Stderr = &progressWriter{report: m.Report, value: Progress{Duration: positiveNumber(source.Format.Duration)}}
		}
		// Always observe write errors in Go, including a disk filling while
		// ffmpeg is running. The child exit status alone loses ENOSPC.
		limit := &limitedOutput{file: out, remaining: ^uint64(0)}
		cmd.Stdout = limit
		if m.ReserveBytes != 0 {
			free := freeBytes(root)
			if free == nil || *free <= m.ReserveBytes {
				return ErrSpace
			}
			limit.remaining = *free - m.ReserveBytes
			limit.available = func() uint64 {
				free := freeBytes(root)
				if free == nil || *free <= m.ReserveBytes {
					return 0
				}
				return *free - m.ReserveBytes
			}
			limit.window = min(limit.remaining, 64<<20)
		}
		// Whichever constraint is reached first determines recovery. A
		// per-movie limit requires a new decision, not an automatic space retry.
		capped := m.MaxOutputBytes > 0 && m.MaxOutputBytes <= limit.remaining
		if capped {
			limit.remaining = m.MaxOutputBytes
		}
		cmd.Env = []string{"LANG=C"}
		err = cmd.Run()
		if limit.noSpace {
			return ErrSpace
		}
		if limit.full {
			if capped {
				return ErrOutputLimit
			}
			return ErrSpace
		}
		if err != nil {
			return ErrEncode
		}
		converted, err := probeStreams(ctx, out, "matroska,webm")
		if err == nil && !hasAudioLanguages(converted.Streams, m.RequiredAudioLanguages) {
			return ErrAudioLanguage
		}
		if err == nil && m.KeepSubtitles && !sameSubtitles(source.Streams, converted.Streams) {
			return ErrSubtitleCopy
		}
		if err != nil || !validConversion(source.Streams, converted.Streams, m.KeepSubtitles) || !decodesCleanly(ctx, out, positiveNumber(source.Format.Duration)) ||
			!tracksComplete(ctx, file, out, source.Streams, converted.Streams) {
			return ErrConversionCheck
		}
	} else {
		buf := make([]byte, 1024*1024)
		for left := m.Size; left > 0; {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			n, err := io.ReadFull(file, buf[:min(int64(len(buf)), left)])
			if err != nil {
				return ErrSource
			}
			if _, err := out.Write(buf[:n]); err != nil {
				return ErrOutput
			}
			left -= int64(n)
		}
	}
	after, err := file.Stat()
	if err != nil || after.Size() != m.Size || !after.ModTime().Equal(before.ModTime()) {
		return ErrSource
	}
	if m.copyModified != nil && !setCopyTime(out, *m.copyModified) {
		return ErrOutput
	}
	info, err := out.Stat()
	if err != nil || m.copyModified != nil && info.ModTime().UnixNano() != *m.copyModified || info.Size() == 0 {
		return ErrOutput
	}
	if err := out.Sync(); errors.Is(err, syscall.ENOSPC) {
		return ErrSpace
	} else if err != nil {
		return ErrOutput
	}
	output := receipt(filepath.Join(dir, final), info)
	if m.Receipt != nil || m.StageID != "" {
		output.Sample, err = sampleFile(out, info.Size())
		if err != nil || (!m.Transcode && output.Sample != input.Sample) {
			return ErrOutput
		}
	}
	if out.Close() != nil {
		return ErrOutput
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if m.ReserveBytes != 0 {
		if free := freeBytes(root); free == nil || *free < m.ReserveBytes {
			return ErrSpace
		}
	}
	if m.StageID != "" && m.StageSource.Health(library) != "verified" {
		return ErrChanged
	}
	if err := guardPublication(); err != nil {
		return err
	}
	if m.StageID != "" {
		if m.StageReady == nil || m.StageSource.Health(library) != "verified" {
			return ErrChanged
		}
		if err := m.StageReady(output); err != nil {
			return err
		}
	}
	return m.publish(root, dir, final, output, func(name string) error {
		staged, err := root.Lstat(temp)
		if err != nil || !os.SameFile(info, staged) || staged.Size() != info.Size() || !staged.ModTime().Equal(info.ModTime()) {
			return ErrOutput
		}
		if err := root.Link(temp, name); os.IsExist(err) {
			return ErrExists
		} else if err != nil {
			return ErrOutput
		}
		return nil
	})
}

// Match 0:V:0 and address audio by output ordinal, independent of any
// attachments, alternate video streams or subtitles in the input.
func conversionCodecs(source []probeStream, reuse bool, encoder string) ([]string, []string) {
	device, args := encoderArgs(encoder)
	if args == nil {
		return nil, nil
	}
	for _, stream := range source {
		if stream.playable() {
			if reuse && stream.Codec == "h264" {
				device = nil
				args = []string{"-c:v", "copy"}
			}
			break
		}
	}
	index := 0
	for _, stream := range source {
		if stream.Type != "audio" {
			continue
		}
		codec := "aac"
		if reuse && stream.Codec == "aac" {
			codec = "copy"
		}
		args = append(args, fmt.Sprintf("-c:a:%d", index), codec)
		if stream.commentary() {
			// Some containers lose disposition flags. Keep a fixed title as
			// well so a later scan cannot count commentary as main audio.
			args = append(args, fmt.Sprintf("-metadata:s:a:%d", index), "title=Commentary", fmt.Sprintf("-disposition:a:%d", index), "+comment")
		}
		if lang := strings.ToLower(stream.Tags.Language); languageTag.MatchString(lang) {
			args = append(args, fmt.Sprintf("-metadata:s:a:%d", index), "language="+lang)
		}
		index++
	}
	return device, args
}

// PreviewName uses the publication path builder without opening a root,
// probing a file or reserving a name. Return only a relative directory.
func (m Movie) PreviewName() (string, string, error) {
	if m.TMDBID <= 0 || strings.TrimSpace(m.Title) == "" || len(m.Year) != 4 || strings.Trim(m.Year, "0123456789") != "" {
		return "", "", ErrSource
	}
	dir, name, err := m.destination()
	return filepath.ToSlash(dir), name, err
}

// LinkedFolder uses the same root casing and title cleanup as publication.
func (m Movie) LinkedFolder() (string, string) {
	root := "TV"
	if m.Shared {
		root = "tv"
	}
	return root, fmt.Sprintf("%s (%s)", m.cleanTitle(), m.Year)
}

func (m Movie) destination() (string, string, error) {
	if m.LinkedSeries && (m.Episode == 0 || strings.Contains(m.FilenameTemplate, "{id}") || m.cleanTitle() == "" || strings.Contains(strings.ToLower(m.cleanTitle()), "{tmdb-")) {
		return "", "", ErrSource
	}
	dir := filepath.Join("Movies", m.name())
	name := m.name()
	if m.LinkedMovie {
		if m.Season != 0 || m.Episode != 0 || m.LinkedSeries || m.cleanTitle() == "" || strings.Contains(m.FilenameTemplate, "{id}") || strings.Contains(strings.ToLower(m.cleanTitle()), "{tmdb-") {
			return "", "", ErrSource
		}
		name = fmt.Sprintf("%s (%s)", m.cleanTitle(), m.Year)
		dir = filepath.Join("Movies", name)
	}
	var episode string
	if m.EpisodeEnd != 0 && (m.Season <= 0 || m.EpisodeEnd <= m.Episode || m.EpisodeEnd > 9999 || m.EpisodeEnd-m.Episode >= 8) {
		return "", "", ErrSource
	}
	if m.Season != 0 || m.Episode != 0 {
		if m.Season < 0 || m.Season > 999 || m.Episode < 1 || m.Episode > 9999 {
			return "", "", ErrSource
		}
		folder := name
		if m.LinkedSeries {
			_, folder = m.LinkedFolder()
			name = m.cleanTitle()
		}
		dir = filepath.Join("TV", folder, fmt.Sprintf("Season %02d", m.Season))
		episode = fmt.Sprintf("S%02dE%02d", m.Season, m.Episode)
		if m.EpisodeEnd != 0 {
			episode += fmt.Sprintf("-E%02d", m.EpisodeEnd)
		}
	}

	if m.FilenameTemplate != "" {
		var err error
		name, err = m.customName(episode)
		if err != nil {
			return "", "", err
		}
	} else if episode != "" {
		name += " - " + episode
	}
	// The catalog must be able to recover the same episode coordinates.
	if episode != "" {
		if m.EpisodeEnd != 0 {
			span, ok := medianame.Combined(name + ".mkv")
			if !ok || span.Season != m.Season || span.First != m.Episode || span.Last != m.EpisodeEnd {
				return "", "", ErrSource
			}
		} else if season, ep, _, ok := medianame.Episode(name + ".mkv"); !ok || season != m.Season || ep != m.Episode {
			return "", "", ErrSource
		}
	}
	if m.MovieEdition != "" {
		label := medianame.EditionLabel(m.MovieEdition)
		if episode != "" || label == "" {
			return "", "", ErrSource
		}
		name += " {edition-" + label + "}"
		if len(name) > 220 {
			return "", "", ErrSource
		}
	}
	if m.Shared {
		top, rest, _ := strings.Cut(dir, string(filepath.Separator))
		dir = filepath.Join(strings.ToLower(top), rest)
	}
	return dir, name, nil
}

// Probe metadata alone cannot establish that the encoded packets decode.
// Use the same pinned descriptor and reject decoder diagnostics even when
// ffmpeg exits successfully. Do not retain or expose decoder output.
func decodesCleanly(ctx context.Context, file *os.File, duration float64) bool {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return false
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-xerror", "-err_detect", "explode", "-nostats", "-progress", "pipe:1", "-protocol_whitelist", "file", "-f", "matroska", "-threads", "2", "-i", "/proc/self/fd/3", "-map", "0:V:0", "-map", "0:a?", "-f", "null", "-")
	cmd.Env = []string{"LANG=C"}
	cmd.ExtraFiles = []*os.File{file}
	var diagnostics decodeDiagnostics
	cmd.Stderr = &diagnostics
	// A cleanly finalized prefix can decode without errors. Streamed MKV
	// files may omit duration, so measure the decoded timeline instead.
	var seconds float64
	cmd.Stdout = &progressWriter{report: func(v Progress) { seconds = v.Seconds }}
	return cmd.Run() == nil && !bool(diagnostics) && coversDuration(duration, seconds)
}

func coversDuration(source, decoded float64) bool {
	if source == 0 {
		return true // No source duration to compare on this input.
	}
	// Allow frame rounding and codec delay, capped at two seconds.
	tolerance := min(2.0, max(0.5, source*0.001))
	return decoded > 0 && decoded >= source-tolerance
}

type decodeDiagnostics bool

func (d *decodeDiagnostics) Write(p []byte) (int, error) {
	if len(p) > 0 {
		*d = true
	}
	return len(p), nil
}

type limitedOutput struct {
	noSpace   bool
	file      io.Writer
	remaining uint64
	full      bool
	available func() uint64
	window    uint64
}

func (l *limitedOutput) Write(p []byte) (int, error) {
	if uint64(len(p)) > l.remaining {
		l.full = true
		return 0, ErrSpace
	}
	// A second import or an external writer can consume space while a
	// long encode runs. Recheck the mounted filesystem at least every
	// 64 MiB and sooner when approaching the configured reserve.
	if l.available != nil {
		if uint64(len(p)) > l.window {
			free := l.available()
			if uint64(len(p)) > free {
				l.noSpace = true
				return 0, ErrSpace
			}
			l.window = min(free, max(uint64(len(p)), 64<<20))
		}
		l.window -= uint64(len(p))
	}
	n, err := l.file.Write(p)
	l.noSpace = errors.Is(err, syscall.ENOSPC)
	l.remaining -= uint64(n)
	return n, err
}
