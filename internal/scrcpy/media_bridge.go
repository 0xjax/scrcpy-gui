package scrcpy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/0xjax/scrcpy-gui/internal/paths"
	"github.com/0xjax/scrcpy-gui/internal/runtime"
)

const remoteMediaDexPath = "/data/local/tmp/scrcpy-media-helper.dex"

var mediaDexMu sync.Mutex

// MediaPlaybackState mirrors Android PlaybackState values emitted by IconHelper --media-watch.
type MediaPlaybackState string

const (
	MediaStateNone      MediaPlaybackState = "none"
	MediaStateStopped   MediaPlaybackState = "stopped"
	MediaStatePlaying   MediaPlaybackState = "playing"
	MediaStatePaused    MediaPlaybackState = "paused"
	MediaStateBuffering MediaPlaybackState = "buffering"
)

// Android PlaybackState action bitmasks (android.media.session.PlaybackState).
const (
	MediaActionStop        int64 = 1 << 0
	MediaActionPause       int64 = 1 << 1
	MediaActionPlay        int64 = 1 << 2
	MediaActionRewind      int64 = 1 << 3
	MediaActionPrev        int64 = 1 << 4
	MediaActionNext        int64 = 1 << 5
	MediaActionFastForward int64 = 1 << 6
	MediaActionSeekTo      int64 = 1 << 8
	MediaActionPlayPause   int64 = 1 << 9
)

// MediaCommand identifies a media transport control action sent back to Android.
type MediaCommand string

const (
	MediaCmdPlay      MediaCommand = "play"
	MediaCmdPause     MediaCommand = "pause"
	MediaCmdPlayPause MediaCommand = "play_pause"
	MediaCmdNext      MediaCommand = "next"
	MediaCmdPrev      MediaCommand = "prev"
	MediaCmdStop      MediaCommand = "stop"
	MediaCmdSeek      MediaCommand = "seek"
)

// DeviceMediaState represents the active Android MediaSession snapshot for system media controls.
type DeviceMediaState struct {
	Active     bool               `json:"active"`
	Package    string             `json:"package"`
	AppName    string             `json:"appName"`
	State      MediaPlaybackState `json:"state"`
	Title      string             `json:"title"`
	Artist     string             `json:"artist"`
	Album      string             `json:"album"`
	DurationMs int64              `json:"durationMs"`
	PositionMs int64              `json:"positionMs"`
	Speed      float64            `json:"speed"`
	Actions    int64              `json:"actions"`
	ArtHash    string             `json:"artHash"`
	Artwork    []byte             `json:"-"`
	UpdatedAt  time.Time          `json:"-"`
}

// IsPlaying reports whether the remote media session is actively playing or buffering.
func (s DeviceMediaState) IsPlaying() bool {
	return s.Active && (s.State == MediaStatePlaying || s.State == MediaStateBuffering)
}

// CanPlay reports whether the session supports Play (or PlayPause).
func (s DeviceMediaState) CanPlay() bool {
	if !s.Active {
		return false
	}
	if s.Actions == 0 {
		return true
	}
	return s.Actions&(MediaActionPlay|MediaActionPlayPause) != 0
}

// CanPause reports whether the session supports Pause (or PlayPause).
func (s DeviceMediaState) CanPause() bool {
	if !s.Active {
		return false
	}
	if s.Actions == 0 {
		return true
	}
	return s.Actions&(MediaActionPause|MediaActionPlayPause) != 0
}

// CanNext reports whether the session supports SkipToNext.
func (s DeviceMediaState) CanNext() bool {
	if !s.Active {
		return false
	}
	if s.Actions == 0 {
		return true
	}
	return s.Actions&MediaActionNext != 0
}

// CanPrev reports whether the session supports SkipToPrevious.
func (s DeviceMediaState) CanPrev() bool {
	if !s.Active {
		return false
	}
	if s.Actions == 0 {
		return true
	}
	return s.Actions&MediaActionPrev != 0
}

// CanStop reports whether the session supports Stop.
func (s DeviceMediaState) CanStop() bool {
	if !s.Active {
		return false
	}
	return s.Actions&MediaActionStop != 0
}

// CanSeek reports whether the session supports seeking and has a known positive duration.
func (s DeviceMediaState) CanSeek() bool {
	if !s.Active || s.DurationMs <= 0 {
		return false
	}
	return s.Actions&MediaActionSeekTo != 0
}

// ParseMediaArtworkLine parses an `ART:<hash>:<base64>` line from IconHelper --media-watch.
func ParseMediaArtworkLine(line string) (hash string, data []byte, ok bool) {
	if !strings.HasPrefix(line, "ART:") {
		return "", nil, false
	}
	rest := line[len("ART:"):]
	sep := strings.IndexByte(rest, ':')
	if sep <= 0 || sep+1 >= len(rest) {
		return "", nil, false
	}
	hash = strings.TrimSpace(rest[:sep])
	b64 := strings.TrimSpace(rest[sep+1:])
	if hash == "" || b64 == "" {
		return "", nil, false
	}
	decoded, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(decoded) == 0 {
		return "", nil, false
	}
	return hash, decoded, true
}

// ParseMediaStateLine parses a `MEDIA:<json>` line from IconHelper --media-watch.
func ParseMediaStateLine(line string) (DeviceMediaState, bool) {
	if !strings.HasPrefix(line, "MEDIA:") {
		return DeviceMediaState{}, false
	}
	payload := strings.TrimSpace(line[len("MEDIA:"):])
	if payload == "" {
		return DeviceMediaState{}, false
	}
	var st DeviceMediaState
	if err := json.Unmarshal([]byte(payload), &st); err != nil {
		return DeviceMediaState{}, false
	}
	st.Package = strings.TrimSpace(st.Package)
	st.AppName = strings.TrimSpace(st.AppName)
	st.Title = strings.TrimSpace(st.Title)
	st.Artist = strings.TrimSpace(st.Artist)
	st.Album = strings.TrimSpace(st.Album)
	st.ArtHash = strings.TrimSpace(st.ArtHash)
	if st.DurationMs < 0 {
		st.DurationMs = 0
	}
	if st.PositionMs < 0 {
		st.PositionMs = 0
	}
	if st.DurationMs > 0 && st.PositionMs > st.DurationMs {
		st.PositionMs = st.DurationMs
	}
	if st.Speed <= 0 {
		st.Speed = 1.0
	}
	if !st.Active {
		st.State = MediaStateNone
	} else {
		switch st.State {
		case MediaStatePlaying, MediaStatePaused, MediaStateBuffering, MediaStateStopped, MediaStateNone:
		default:
			st.State = MediaStateNone
		}
	}
	st.UpdatedAt = time.Now()
	return st, true
}

// FormatMediaCommandLine encodes a MediaCommand into an IconHelper --media-watch stdin directive.
func FormatMediaCommandLine(cmd MediaCommand, seekPosMs int64) (string, bool) {
	switch cmd {
	case MediaCmdPlay:
		return "CMD:PLAY", true
	case MediaCmdPause:
		return "CMD:PAUSE", true
	case MediaCmdPlayPause:
		return "CMD:PLAY_PAUSE", true
	case MediaCmdNext:
		return "CMD:NEXT", true
	case MediaCmdPrev:
		return "CMD:PREV", true
	case MediaCmdStop:
		return "CMD:STOP", true
	case MediaCmdSeek:
		if seekPosMs < 0 {
			seekPosMs = 0
		}
		return "CMD:SEEK:" + strconv.FormatInt(seekPosMs, 10), true
	default:
		return "", false
	}
}

// MediaWatchHandle allows callers to send transport commands into an active WatchDeviceMedia session.
type MediaWatchHandle struct {
	mu     sync.Mutex
	stdin  io.WriteCloser
	closed bool
}

// SendCommand writes a transport command line to the active Android media watcher.
func (h *MediaWatchHandle) SendCommand(cmd MediaCommand, seekPosMs int64) error {
	if h == nil {
		return errors.New("media watcher inactive")
	}
	line, ok := FormatMediaCommandLine(cmd, seekPosMs)
	if !ok {
		return fmt.Errorf("unsupported media command: %s", cmd)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || h.stdin == nil {
		return errors.New("media watcher closed")
	}
	_, err := io.WriteString(h.stdin, line+"\n")
	return err
}

func (h *MediaWatchHandle) closeGracefully() {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.closed = true
	if h.stdin != nil {
		_, _ = io.WriteString(h.stdin, "CMD:QUIT\n")
		_ = h.stdin.Close()
		h.stdin = nil
	}
}

// WatchDeviceMedia pushes the embedded dex helper to a dedicated remote path and streams Android
// MediaSession state and artwork updates over ADB until ctx is canceled or the helper exits.
// When ready, onReady receives a handle for sending Play/Pause/Next/Prev/Stop/Seek commands.
func WatchDeviceMedia(
	ctx context.Context,
	p *paths.Paths,
	serial string,
	onReady func(*MediaWatchHandle),
	onUpdate func(DeviceMediaState),
) error {
	adbExe := runtime.AdbExe(p)
	if _, err := os.Stat(adbExe); err != nil {
		return errors.New("未找到 adb.exe")
	}
	tempDex, err := extractIconDexToTemp()
	if err != nil {
		return err
	}

	scrcpyDir := filepath.Dir(adbExe)
	mediaDexMu.Lock()
	pushCtx, cancelPush := context.WithTimeout(ctx, 8*time.Second)
	pushRes := RunCommandCapture(pushCtx, adbExe, adbArgs(serial, "push", tempDex, remoteMediaDexPath), scrcpyDir, 8*time.Second)
	cancelPush()
	mediaDexMu.Unlock()
	if pushRes.ExitCode != 0 {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		msg := strings.TrimSpace(pushRes.Output)
		if msg == "" {
			msg = "推送媒体控制助手到手机失败"
		}
		return errors.New(msg)
	}

	defer func() {
		mediaDexMu.Lock()
		cleanCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		_ = RunCommandCapture(cleanCtx, adbExe, adbArgs(serial, "shell", "rm", "-f", remoteMediaDexPath), scrcpyDir, 4*time.Second)
		cancel()
		mediaDexMu.Unlock()
	}()

	shellCmd := fmt.Sprintf(
		"chmod 444 %s 2>/dev/null; CLASSPATH=%s app_process / IconHelper --media-watch",
		remoteMediaDexPath,
		remoteMediaDexPath,
	)
	cmd := exec.Command(adbExe, adbArgs(serial, "shell", shellCmd)...)
	cmd.Dir = scrcpyDir
	hideWindow(cmd)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return err
	}

	handle := &MediaWatchHandle{stdin: stdin}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			handle.closeGracefully()
			select {
			case <-done:
			case <-time.After(350 * time.Millisecond):
				if cmd.Process != nil {
					_ = cmd.Process.Kill()
				}
			}
		case <-done:
			handle.closeGracefully()
		}
	}()

	readyNotified := false
	var (
		cachedArtHash string
		cachedArtData []byte
		helperErr     string
	)

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		switch {
		case line == "OK:MEDIA_WATCH":
			if !readyNotified {
				readyNotified = true
				if onReady != nil {
					onReady(handle)
				}
			}
		case strings.HasPrefix(line, "ART:"):
			if hash, data, ok := ParseMediaArtworkLine(line); ok {
				cachedArtHash = hash
				cachedArtData = data
			}
		case strings.HasPrefix(line, "MEDIA:"):
			if st, ok := ParseMediaStateLine(line); ok {
				if st.Active && st.ArtHash != "" && st.ArtHash == cachedArtHash && len(cachedArtData) > 0 {
					st.Artwork = cachedArtData
				}
				if onUpdate != nil {
					onUpdate(st)
				}
			}
		case strings.HasPrefix(line, "ERR:MEDIA:") && helperErr == "":
			helperErr = strings.TrimSpace(strings.TrimPrefix(line, "ERR:MEDIA:"))
		}
	}

	waitErr := cmd.Wait()
	close(done)

	if ctx.Err() != nil {
		return ctx.Err()
	}
	if helperErr != "" {
		return errors.New(helperErr)
	}
	if scanErr := scanner.Err(); scanErr != nil && waitErr == nil {
		return scanErr
	}
	if waitErr != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return errors.New(msg)
		}
		return waitErr
	}
	return nil
}

// DispatchMediaSessionCommand sends a one-shot fallback media transport command via `cmd media_session dispatch`.
func DispatchMediaSessionCommand(ctx context.Context, p *paths.Paths, serial string, cmd MediaCommand) error {
	var action string
	switch cmd {
	case MediaCmdPlay:
		action = "play"
	case MediaCmdPause:
		action = "pause"
	case MediaCmdPlayPause:
		action = "play-pause"
	case MediaCmdNext:
		action = "next"
	case MediaCmdPrev:
		action = "previous"
	case MediaCmdStop:
		action = "stop"
	default:
		return fmt.Errorf("unsupported fallback media command: %s", cmd)
	}
	res, err := runADBCommand(ctx, p, 3*time.Second, adbArgs(serial, "shell", "cmd", "media_session", "dispatch", action)...)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(res.Output)
		if msg == "" {
			msg = "发送媒体控制命令失败"
		}
		return errors.New(msg)
	}
	return nil
}
