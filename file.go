package howen

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	// MaxChannels is the most channels a [ChannelList] holds, and the highest channel
	// number it accepts. Howen ME recorders have eight or sixteen inputs at most.
	MaxChannels = 64

	// MaxFiles is the most files a [FileList] decodes. A search page far larger than any
	// recorder sends is still refused, so a small body cannot ask for an unbounded slice.
	MaxFiles = 10000
)

// ErrTooMany means a list in a JSON body is longer than the cap for its type.
var ErrTooMany = errors.New("howen: list longer than its cap")

// A FileType is the ft field: what kind of file a search, a transfer or a notification
// is about.
type FileType uint8

// The file types of V2.6. The pairs matter for storage policy: an alarm recording and an
// alarm snapshot are what a server usually wants to pull, and the general recording is
// what it usually does not.
const (
	FileUnknown        FileType = 0
	FileRecording      FileType = 1
	FileAlarmRecording FileType = 2
	FileSnapshot       FileType = 3
	FileAlarmSnapshot  FileType = 4
	FileUpgrade        FileType = 5
	FileLog            FileType = 6
	FileConfiguration  FileType = 7
)

var fileTypeNames = map[FileType]string{
	FileUnknown:        "unknown",
	FileRecording:      "recording",
	FileAlarmRecording: "alarm recording",
	FileSnapshot:       "snapshot",
	FileAlarmSnapshot:  "alarm snapshot",
	FileUpgrade:        "upgrade",
	FileLog:            "log",
	FileConfiguration:  "configuration",
}

// String names the file type for a log line.
func (f FileType) String() string {
	if name, ok := fileTypeNames[f]; ok {
		return name
	}
	return fmt.Sprintf("file type %d", uint8(f))
}

// UnmarshalJSON accepts the type quoted or bare.
func (f *FileType) UnmarshalJSON(b []byte) error { return jsonUint(b, 8, f) }

// MarshalJSON writes the quoted decimal form.
func (f FileType) MarshalJSON() ([]byte, error) { return quoteDecimal(int64(f)), nil }

// A ChannelList is the chl field: video channels, counted from 1, written as one string
// with semicolons between them, as in "1;2;5". It is a []int here because that is what
// callers want, and the semicolons are this type's business.
type ChannelList []int

// UnmarshalJSON reads the semicolon-separated form. Empty entries are skipped rather
// than treated as an error: "1;2;" has appeared in the wild. A list longer than
// [MaxChannels] returns [ErrTooMany], and a channel outside 1 to [MaxChannels] is an
// error.
func (l *ChannelList) UnmarshalJSON(b []byte) error {
	s, err := unquote(b)
	if err != nil {
		return err
	}
	var out ChannelList
	for rest := s; rest != ""; {
		var field string
		field, rest, _ = strings.Cut(rest, ";")
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		if len(out) == MaxChannels {
			return fmt.Errorf("%w: more than %d channels", ErrTooMany, MaxChannels)
		}
		n, err := strconv.Atoi(field)
		if err != nil {
			return fmt.Errorf("howen: %q is not a channel list: %w", truncate(s), err)
		}
		if n < 1 || n > MaxChannels {
			return fmt.Errorf("howen: channel %d is outside 1 to %d", n, MaxChannels)
		}
		out = append(out, n)
	}
	*l = out
	return nil
}

// truncate shortens a value copied into an error message.
func truncate(s string) string {
	const limit = 64
	if len(s) > limit {
		return s[:limit] + "..."
	}
	return s
}

// MarshalJSON writes the semicolon-separated form.
func (l ChannelList) MarshalJSON() ([]byte, error) {
	fields := make([]string, len(l))
	for i, ch := range l {
		fields[i] = strconv.Itoa(ch)
	}
	return []byte(strconv.Quote(strings.Join(fields, ";"))), nil
}

// String writes the list the way the protocol does.
func (l ChannelList) String() string {
	fields := make([]string, len(l))
	for i, ch := range l {
		fields[i] = strconv.Itoa(ch)
	}
	return strings.Join(fields, ";")
}

// A StorageList is the ml field: storage locations by name, semicolons between them, as
// in "sd1;hd1". V2.6 marks the field not implemented, so a recorder may well search
// everything whatever is sent here.
type StorageList []string

// UnmarshalJSON reads the semicolon-separated form.
func (l *StorageList) UnmarshalJSON(b []byte) error {
	s, err := unquote(b)
	if err != nil {
		return err
	}
	var out StorageList
	for _, field := range strings.Split(s, ";") {
		if field = strings.TrimSpace(field); field != "" {
			out = append(out, field)
		}
	}
	*l = out
	return nil
}

// MarshalJSON writes the semicolon-separated form.
func (l StorageList) MarshalJSON() ([]byte, error) {
	return []byte(strconv.Quote(strings.Join(l, ";"))), nil
}

// A FileSearchRequest is the body of a [FileSearch] frame: what has the recorder got on
// disk for this time range, on these channels, of this type. The times are the recorder's own clock,
// so send them in the recorder's zone.
type FileSearchRequest struct {
	Session  string      `json:"ss"`
	Start    Clock       `json:"st"`
	End      Clock       `json:"et"`
	Channels ChannelList `json:"chl"`
	FileType FileType    `json:"ft"`

	// Storage narrows the search to named storage. Optional, and not implemented in
	// V2.6.
	Storage StorageList `json:"ml,omitempty"`

	// Server asks the recorder to open a second connection for the answer, given as
	// host:port. Without it the answer comes back on the signal link.
	Server String `json:"srv,omitempty"`
}

// A FileInfo is one file a search found.
type FileInfo struct {
	Start    Clock       `json:"st"`
	End      Clock       `json:"et"`
	Channels ChannelList `json:"chl"`
	FileType FileType    `json:"ft"`

	// Name is the path on the recorder, as in "/mnt/sd1/20170111.jpg". It is what a
	// [FileTransferRequest] asks for.
	Name String `json:"fn"`

	// Size is in bytes, Duration in seconds. Either can be absent: the document's own
	// sample leaves the duration out.
	Size     *Int64 `json:"fs,omitempty"`
	Duration *Int64 `json:"fd,omitempty"`
}

// A FileList is the fi field of a search answer. The document calls it a list and prints
// it as a single object, so this type takes either and always yields a slice.
type FileList []FileInfo

// UnmarshalJSON accepts an array of files, a single file object, or nothing. An array
// is decoded one element at a time and stops with [ErrTooMany] at [MaxFiles].
func (l *FileList) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	switch {
	case s == "" || s == "null":
		*l = nil
		return nil
	case strings.HasPrefix(s, "["):
		out, err := decodeFiles(b)
		if err != nil {
			return err
		}
		*l = out
		return nil
	default:
		var one FileInfo
		if err := json.Unmarshal(b, &one); err != nil {
			return fmt.Errorf("howen: decoding file information: %w", err)
		}
		*l = FileList{one}
		return nil
	}
}

func decodeFiles(b []byte) (FileList, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	if _, err := dec.Token(); err != nil { // the opening bracket
		return nil, fmt.Errorf("howen: decoding file list: %w", err)
	}
	var out FileList
	for dec.More() {
		if len(out) == MaxFiles {
			return nil, fmt.Errorf("%w: more than %d files", ErrTooMany, MaxFiles)
		}
		var fi FileInfo
		if err := dec.Decode(&fi); err != nil {
			return nil, fmt.Errorf("howen: decoding file list: %w", err)
		}
		out = append(out, fi)
	}
	if _, err := dec.Token(); err != nil { // the closing bracket
		return nil, fmt.Errorf("howen: decoding file list: %w", err)
	}
	return out, nil
}

// A FileSearchAnswer is the body of a [FileSearchResult] frame, one page of an answer.
// [CodeMoreData] means another page follows and this one has files; [CodeSearchFinished]
// closes the search and carries none.
type FileSearchAnswer struct {
	Session string   `json:"ss"`
	Code    Errno    `json:"err"`
	Files   FileList `json:"fi,omitempty"`
}

// A TransferAction is the act field of a transfer request: which way the file moves.
type TransferAction uint8

// The two directions. Downloading from the device is the normal one for telematics;
// downloading from the server is how a recorder is given a file, a firmware image
// included.
const (
	TransferFromDevice TransferAction = 0
	TransferFromServer TransferAction = 1
)

// String names the direction for a log line.
func (a TransferAction) String() string {
	switch a {
	case TransferFromDevice:
		return "from device"
	case TransferFromServer:
		return "from server"
	default:
		return fmt.Sprintf("transfer action %d", uint8(a))
	}
}

// UnmarshalJSON accepts the action quoted or bare.
func (a *TransferAction) UnmarshalJSON(b []byte) error { return jsonUint(b, 8, a) }

// MarshalJSON writes the quoted decimal form.
func (a TransferAction) MarshalJSON() ([]byte, error) { return quoteDecimal(int64(a)), nil }

// A FileTransferRequest is the body of a [FileTransfer] frame. The file itself travels as
// [MediaData] packets on a media link the recorder opens for it, and a zero-length packet
// marks the end; see [MediaPacket.EndOfFile].
type FileTransferRequest struct {
	Session string         `json:"ss"`
	Action  TransferAction `json:"act"`

	// Server is where to put the file or fetch it from, host:port. The recorder opens
	// a connection to it and registers that connection with [PurposeFile].
	Server String `json:"srv"`

	FileType FileType `json:"ft"`

	// Name is the file on the recorder. An empty name lets the recorder choose one.
	Name String `json:"fn"`

	// Size is in bytes.
	Size *Int64 `json:"fs,omitempty"`

	// Offset is where to start, in bytes from the beginning, which is how a broken
	// transfer resumes.
	//
	// The document contradicts itself here: its field table calls this one fo while the
	// sample beside it, and the answer, both write of. This library sends and accepts
	// of, which is two sources against one.
	Offset *Int64 `json:"of,omitempty"`
}

// A FileTransferAnswer is the body of a [FileTransferAck] frame: the recorder accepting a
// transfer and saying where it will start from.
type FileTransferAnswer struct {
	Session string `json:"ss"`
	Code    Errno  `json:"err"`

	// Offset is where the recorder is resuming from, which need not be the offset that
	// was asked for.
	Offset *Int64 `json:"of,omitempty"`
}

// A FileNotification is the body of a [FileNotify] frame: the recorder announcing,
// unasked, that a file now exists — an alarm clip, a snapshot, a log. Nothing is
// transferred until the server asks for it with a [FileTransferRequest].
//
// The session is marked mandatory by the document and left out of the sample printed
// beside it, so it can be empty.
type FileNotification struct {
	Session  string   `json:"ss,omitempty"`
	FileType FileType `json:"ft"`
	Name     String   `json:"fn"`
}
