// Package browser implements Sookit's Chrome browser bridge: the extension
// framing protocol (little-endian length-prefixed JSON), the Native Messaging
// host entry logic, the per-user local IPC channel between the host and the
// desktop app, and Chrome host registration diagnostics.
//
// The protocol is wire-compatible with the old PyQt6 build: the bundled
// browser-extension and packaging/com.sookit.browser.json need no changes.
package browser

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	// HostName is the Chrome Native Messaging host name.
	HostName = "com.sookit.browser"
	// ExtensionID is the pinned Chrome extension ID (derived from manifest "key").
	ExtensionID = "inplhidhdgncdjkkmbfcocedkabbaghn"
	// ExtensionOrigin is the only origin the host accepts requests from.
	ExtensionOrigin = "chrome-extension://" + ExtensionID + "/"

	// MaxMessageBytes is the largest JSON payload allowed in one frame.
	MaxMessageBytes = 16 * 1024

	MaxVideoTitleLength    = 500
	MaxVideoChannelLength  = 200
	MaxVideoDurationSecond = 7 * 24 * 60 * 60
	MaxVideoCoverURLLength = 2048

	// BestVideoFormat is the yt-dlp format selector used by download_best.
	BestVideoFormat = "bestvideo*+bestaudio/best"

	// HostExecutableName is the Native Messaging host executable file name.
	HostExecutableName = "sookit-native-host.exe"
)

// ActionSet is a set of browser bridge action names.
type ActionSet map[string]struct{}

func newActionSet(actions ...string) ActionSet {
	set := make(ActionSet, len(actions))
	for _, action := range actions {
		set[action] = struct{}{}
	}
	return set
}

func unionActionSets(sets ...ActionSet) ActionSet {
	out := make(ActionSet)
	for _, set := range sets {
		for action := range set {
			out[action] = struct{}{}
		}
	}
	return out
}

// Contains reports whether action is in the set.
func (s ActionSet) Contains(action string) bool {
	_, ok := s[action]
	return ok
}

// Sorted returns the action names in ascending order.
func (s ActionSet) Sorted() []string {
	out := make([]string, 0, len(s))
	for action := range s {
		out = append(out, action)
	}
	// Small sets; insertion sort keeps the package free of an extra import in
	// callers that only need a stable capability listing.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

var (
	// BrowserActions are page actions accepted from the extension content scripts.
	BrowserActions = newActionSet("sniff", "download_best", "download_cover", "parse_gif", "monitor")
	// ControlActions are control actions that carry no page URL.
	ControlActions = newActionSet("status", "launch", "activate")
	// HostControlActions are the control actions the Chrome host may forward.
	HostControlActions = newActionSet("status", "launch")
	// LocalControlActions are the control actions the local IPC channel may forward.
	LocalControlActions = newActionSet("status", "activate")
	// HostActions are all actions accepted by the Native Messaging host.
	HostActions = unionActionSets(BrowserActions, HostControlActions)
	// LocalActions are all actions accepted by the desktop app's local channel.
	LocalActions = unionActionSets(BrowserActions, LocalControlActions)
)

var (
	errUnsupportedAction = errors.New("不支持的浏览器请求")
	errVideoURL          = errors.New("仅支持 HTTPS YouTube 视频链接")
	errVideoID           = errors.New("没有找到有效的 YouTube 视频 ID")
	errXStatusURL        = errors.New("仅支持 HTTPS X 状态链接")
)

const (
	maxURLLength = 4096
	youtubeWatch = "https://www.youtube.com/watch?v="
)

// VideoMetadata is the cleaned, allow-listed display metadata attached to
// download_best, download_cover and monitor requests.
type VideoMetadata struct {
	Title    string `json:"title,omitempty"`
	Channel  string `json:"channel,omitempty"`
	Duration int    `json:"duration,omitempty"`
	CoverURL string `json:"cover_url,omitempty"`
}

// Request is a validated browser bridge request.
type Request struct {
	Action        string         `json:"action"`
	URL           string         `json:"url,omitempty"`
	VideoMetadata *VideoMetadata `json:"video_metadata,omitempty"`
}

func isYouTubeHost(host string) bool {
	switch host {
	case "youtube.com", "www.youtube.com", "m.youtube.com":
		return true
	}
	return false
}

func isXHost(host string) bool {
	switch host {
	case "x.com", "www.x.com", "twitter.com", "www.twitter.com":
		return true
	}
	return false
}

// escapedPath returns the raw path spelling, so percent-encoded lookalikes
// cannot pass the exact "/watch" or "/status/<id>" checks.
func escapedPath(u *url.URL) string {
	return u.EscapedPath()
}

// youtubeWatchID mirrors urllib.parse.parse_qs(query, keep_blank_values=False):
// semicolons are not separators, '+' decodes to a space, blank values are
// dropped, and exactly one non-blank "v" value is accepted.
func youtubeWatchID(query string) string {
	var ids []string
	for _, part := range strings.Split(query, "&") {
		if part == "" {
			continue
		}
		key, value, hasValue := strings.Cut(part, "=")
		decodedKey, err := url.QueryUnescape(key)
		if err != nil {
			decodedKey = key
		}
		if decodedKey != "v" || !hasValue {
			continue
		}
		decodedValue, err := url.QueryUnescape(value)
		if err != nil {
			decodedValue = value
		}
		if decodedValue == "" {
			continue
		}
		ids = append(ids, decodedValue)
	}
	if len(ids) == 1 {
		return ids[0]
	}
	return ""
}

// preprocessURLText mirrors Python 3.10+ urllib.parse.urlsplit: leading C0
// controls and spaces are stripped, and tabs/newlines are removed everywhere.
func preprocessURLText(text string) string {
	text = strings.TrimLeftFunc(text, func(r rune) bool { return r <= 0x20 })
	if strings.IndexAny(text, "\t\r\n") >= 0 {
		text = strings.Map(func(r rune) rune {
			if r == '\t' || r == '\r' || r == '\n' {
				return -1
			}
			return r
		}, text)
	}
	return text
}

// hasCredentials mirrors Python's urlsplit check `parts.username or
// parts.password`: an entirely empty userinfo ("https://@host") counts as no
// credentials and passes, while any username or password rejects the URL.
func hasCredentials(u *url.URL) bool {
	if u.User == nil {
		return false
	}
	if u.User.Username() != "" {
		return true
	}
	_, hasPassword := u.User.Password()
	return hasPassword
}

// portIsAllowed mirrors Python's urlsplit(...).port in (None, 443): an empty
// port or any numeric spelling of 443 is accepted; out-of-range or non-numeric
// ports make the URL invalid.
func portIsAllowed(port string) bool {
	if port == "" {
		return true
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 0 || number > 65535 {
		return false
	}
	return number == 443
}

// NormalizeVideoURL accepts only single HTTPS YouTube video links and returns
// the canonical watch URL, dropping playlist, time and other parameters.
func NormalizeVideoURL(value any) (string, error) {
	text, ok := value.(string)
	if !ok || utf8.RuneCountInString(text) > maxURLLength {
		return "", errors.New("视频链接无效")
	}
	u, err := url.Parse(preprocessURLText(text))
	if err != nil {
		return "", errVideoURL
	}
	if u.Scheme != "https" || hasCredentials(u) || !portIsAllowed(u.Port()) {
		return "", errVideoURL
	}
	host := strings.ToLower(u.Hostname())
	path := escapedPath(u)
	var videoID string
	switch {
	case host == "youtu.be":
		videoID = strings.TrimPrefix(path, "/")
	case isYouTubeHost(host):
		switch {
		case path == "/watch":
			videoID = youtubeWatchID(u.RawQuery)
		case strings.HasPrefix(path, "/shorts/"), strings.HasPrefix(path, "/live/"):
			parts := strings.Split(path, "/")
			if len(parts) > 2 {
				videoID = parts[2]
			}
		}
	default:
		return "", errVideoURL
	}
	if !videoIDPattern.MatchString(videoID) {
		return "", errVideoID
	}
	return youtubeWatch + videoID, nil
}

var (
	videoIDPattern    = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	xStatusPathRegexp = regexp.MustCompile(`^/(?:[^/]+/status/|i/web/status/)[0-9]+(?:/(?:video|photo)/[0-9]+)?/?$`)
	xMediaSuffixRe    = regexp.MustCompile(`/(?:video|photo)/[0-9]+/?$`)
)

// NormalizeXStatusURL accepts only HTTPS X/Twitter status links and strips the
// media index suffix (video/photo/<n>) and query string.
func NormalizeXStatusURL(value any) (string, error) {
	text, ok := value.(string)
	if !ok || utf8.RuneCountInString(text) > maxURLLength {
		return "", errors.New("状态链接无效")
	}
	u, err := url.Parse(preprocessURLText(text))
	if err != nil {
		return "", errXStatusURL
	}
	host := strings.ToLower(u.Hostname())
	if u.Scheme != "https" || !isXHost(host) || hasCredentials(u) || !portIsAllowed(u.Port()) {
		return "", errXStatusURL
	}
	path := escapedPath(u)
	if !xStatusPathRegexp.MatchString(path) {
		return "", errXStatusURL
	}
	path = xMediaSuffixRe.ReplaceAllString(path, "")
	path = strings.TrimRight(path, "/")
	return "https://x.com" + path, nil
}

// NormalizeBrowserURL selects the allowed URL boundary for a browser action:
// parse_gif accepts X status links, download_cover/monitor accept YouTube only,
// sniff/download_best accept either.
func NormalizeBrowserURL(value any, action string) (string, error) {
	switch action {
	case "parse_gif":
		return NormalizeXStatusURL(value)
	case "download_cover", "monitor":
		return NormalizeVideoURL(value)
	case "sniff", "download_best":
		normalized, videoErr := NormalizeVideoURL(value)
		if videoErr == nil {
			return normalized, nil
		}
		if normalized, xErr := NormalizeXStatusURL(value); xErr == nil {
			return normalized, nil
		}
		return "", videoErr
	default:
		return "", errUnsupportedAction
	}
}

// CleanDisplayText strips control characters to spaces, collapses all
// whitespace to single spaces and truncates to maxLength code points. Non-string
// values yield "".
func CleanDisplayText(value any, maxLength int) string {
	text, ok := value.(string)
	if !ok || maxLength <= 0 {
		return ""
	}
	cleaned := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, text)
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	runes := []rune(cleaned)
	if len(runes) > maxLength {
		runes = runes[:maxLength]
	}
	return string(runes)
}

func integerValue(value any) (int64, bool) {
	switch n := value.(type) {
	case int:
		return int64(n), true
	case int8:
		return int64(n), true
	case int16:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case uint:
		if uint64(n) > uint64(^uint64(0)>>1) {
			return 0, false
		}
		return int64(n), true
	case uint8:
		return int64(n), true
	case uint16:
		return int64(n), true
	case uint32:
		return int64(n), true
	case uint64:
		if n > 1<<62 {
			return 0, false
		}
		return int64(n), true
	case json.Number:
		// json.Number("5.0") is a float in Python's json.loads and must be rejected.
		i, err := n.Int64()
		if err != nil {
			return 0, false
		}
		return i, true
	default:
		return 0, false
	}
}

func validXCoverURL(value string) bool {
	u, err := url.Parse(value)
	if err != nil {
		return false
	}
	if u.Scheme != "https" || hasCredentials(u) {
		return false
	}
	if strings.ToLower(u.Hostname()) != "pbs.twimg.com" {
		return false
	}
	if !portIsAllowed(u.Port()) {
		return false
	}
	return strings.HasPrefix(escapedPath(u), "/")
}

// ValidateVideoMetadata returns the cleaned metadata, or nil when no field
// survives validation. Unknown keys are dropped.
func ValidateVideoMetadata(value any) *VideoMetadata {
	message, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	out := &VideoMetadata{
		Title:   CleanDisplayText(message["title"], MaxVideoTitleLength),
		Channel: CleanDisplayText(message["channel"], MaxVideoChannelLength),
	}
	if duration, ok := integerValue(message["duration"]); ok && duration > 0 && duration <= MaxVideoDurationSecond {
		out.Duration = int(duration)
	}
	if cover, ok := message["cover_url"].(string); ok && utf8.RuneCountInString(cover) <= MaxVideoCoverURLLength && validXCoverURL(cover) {
		out.CoverURL = cover
	}
	if out.Title == "" && out.Channel == "" && out.Duration == 0 && out.CoverURL == "" {
		return nil
	}
	return out
}

// ValidateRequest applies the browser bridge allow-list and URL normalization
// to a decoded JSON object. allowed selects which channel scope is accepted
// (BrowserActions for tests/extension scope, HostActions for the Chrome host,
// LocalActions for the desktop app's local channel).
func ValidateRequest(message any, allowed ActionSet) (Request, error) {
	object, ok := message.(map[string]any)
	if !ok {
		return Request{}, errUnsupportedAction
	}
	action, ok := object["action"].(string)
	if !ok || !allowed.Contains(action) {
		return Request{}, errUnsupportedAction
	}
	request := Request{Action: action}
	if ControlActions.Contains(action) {
		return request, nil
	}
	normalized, err := NormalizeBrowserURL(object["url"], action)
	if err != nil {
		return Request{}, err
	}
	request.URL = normalized
	switch action {
	case "download_best", "download_cover", "monitor":
		if metadata := ValidateVideoMetadata(object["video_metadata"]); metadata != nil {
			request.VideoMetadata = metadata
		}
	}
	return request, nil
}

func marshalJSON(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{10}), nil
}

// encodePayload marshals value without HTML escaping and rejects payloads
// outside 1..MaxMessageBytes.
func encodePayload(value any) ([]byte, error) {
	payload, err := marshalJSON(value)
	if err != nil {
		return nil, fmt.Errorf("无法编码消息：%w", err)
	}
	if len(payload) == 0 || len(payload) > MaxMessageBytes {
		return nil, errors.New("消息过长")
	}
	return payload, nil
}

// EncodeMessage returns a little-endian uint32 length-prefixed UTF-8 JSON frame.
func EncodeMessage(message any) ([]byte, error) {
	payload, err := encodePayload(message)
	if err != nil {
		return nil, err
	}
	frame := make([]byte, 4+len(payload))
	binary.LittleEndian.PutUint32(frame[:4], uint32(len(payload)))
	copy(frame[4:], payload)
	return frame, nil
}

// DecodeMessage validates one complete frame (exact length, object payload) and
// returns the decoded JSON object. Numbers are json.Number so integer fields
// keep Python's int-vs-float distinction.
func DecodeMessage(frame []byte) (map[string]any, error) {
	if len(frame) < 4 {
		return nil, errors.New("消息头不完整")
	}
	size := binary.LittleEndian.Uint32(frame[:4])
	if size == 0 || size > MaxMessageBytes || uint64(len(frame)) != uint64(size)+4 {
		return nil, errors.New("消息长度无效")
	}
	value, err := decodePayload(frame[4:])
	if err != nil {
		return nil, err
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("消息必须是对象")
	}
	return object, nil
}

func decodePayload(payload []byte) (any, error) {
	if !utf8.Valid(payload) {
		return nil, errors.New("消息不是有效的 UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("消息不是有效的 JSON：%w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, errors.New("消息不是有效的 JSON：存在多余内容")
	}
	return value, nil
}

// ReadMessage reads one Chrome Native Messaging frame from a stream, handling
// partial reads and rejecting truncated, empty or oversized messages.
func ReadMessage(reader io.Reader) (map[string]any, error) {
	header := make([]byte, 4)
	if _, err := io.ReadFull(reader, header); err != nil {
		return nil, errors.New("Chrome 消息不完整")
	}
	size := binary.LittleEndian.Uint32(header)
	if size == 0 || size > MaxMessageBytes {
		return nil, errors.New("Chrome 消息长度无效")
	}
	frame := make([]byte, 4+size)
	copy(frame, header)
	if _, err := io.ReadFull(reader, frame[4:]); err != nil {
		return nil, errors.New("Chrome 消息不完整")
	}
	return DecodeMessage(frame)
}

// WriteMessage encodes message and writes the whole frame to writer.
func WriteMessage(writer io.Writer, message any) error {
	frame, err := EncodeMessage(message)
	if err != nil {
		return err
	}
	return writeAll(writer, frame)
}

func writeAll(writer io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := writer.Write(data)
		if n > 0 {
			data = data[n:]
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}
