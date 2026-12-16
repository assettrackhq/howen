package howen

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAppendJSONFrame(t *testing.T) {
	out, err := AppendJSON(nil, StatusSubscribe, StatusSubscription{
		Session: "28081102",
		Content: ContentSupported,
	})
	if err != nil {
		t.Fatal(err)
	}
	f, n, err := ParseFrame(out)
	if err != nil {
		t.Fatal(err)
	}
	if n != len(out) {
		t.Errorf("frame is %d bytes of %d", n, len(out))
	}
	if f.Type != StatusSubscribe {
		t.Errorf("type is %s, want StatusSubscribe", f.Type)
	}
	const want = `{"ss":"28081102","ct":"0x07ef"}`
	if string(f.Payload) != want {
		t.Errorf("body is %s, want %s", f.Payload, want)
	}
}

// The sample in the document writes every number as a quoted string, including the ones
// its own field table calls integers.
func TestRegistrationFromSample(t *testing.T) {
	const sample = `{"dn":"400000001","guid":"","ss":"28081102",` +
		`"at":"5","mb":"13800138000","dt":"0x4000",` +
		`"dtu":"2017-01-01 00:10:11","ap":"cmnet","ver":"V1.00.009"}`

	var r Registration
	if err := json.Unmarshal([]byte(sample), &r); err != nil {
		t.Fatal(err)
	}
	if r.DeviceNumber != "400000001" || r.Session != "28081102" {
		t.Errorf("identity decoded as %q / %q", r.DeviceNumber, r.Session)
	}
	if r.Network != Network4G {
		t.Errorf("network is %s, want 4G", r.Network)
	}
	if r.Device != 0x4000 {
		t.Errorf("device type is %s, want 0x4000", r.Device)
	}
	// The one piece of the device type the document explains, and the one a server
	// needs: asking channel 5 of a four-channel recorder is an error per request.
	if got := r.Device.Channels(); got != 4 {
		t.Errorf("device type says %d channels, want 4", got)
	}
	if r.Time.Empty() || r.Firmware != "V1.00.009" {
		t.Errorf("clock %q, firmware %q", r.Time, r.Firmware)
	}
	// An empty GUID is a field the document itself marks reserved, not a failure.
	if r.GUID != "" {
		t.Errorf("GUID is %q, want empty", r.GUID)
	}
}

func TestMediaRegistrationOptionalFields(t *testing.T) {
	var live MediaRegistration
	if err := json.Unmarshal([]byte(`{"ss":"1","dn":"400000001","at":"5","mt":"1","ch":"2"}`), &live); err != nil {
		t.Fatal(err)
	}
	if live.Purpose != PurposeLive || live.Channel != 2 {
		t.Errorf("live link decoded as %s channel %d", live.Purpose, live.Channel)
	}
	// A live link sends neither field, and absent has to stay distinguishable from
	// zero: offset 0 means start from the beginning, no offset means not a transfer.
	if live.Offset != nil || live.FileType != nil {
		t.Errorf("live link carries offset %v and file type %v", live.Offset, live.FileType)
	}

	var resume MediaRegistration
	if err := json.Unmarshal([]byte(`{"ss":"1","mt":"4","of":"0","ft":"2"}`), &resume); err != nil {
		t.Fatal(err)
	}
	if resume.Offset == nil || *resume.Offset != 0 {
		t.Errorf("offset decoded as %v, want a pointer to 0", resume.Offset)
	}
	if resume.FileType == nil || *resume.FileType != FileAlarmRecording {
		t.Errorf("file type decoded as %v, want alarm recording", resume.FileType)
	}
}

func TestErrno(t *testing.T) {
	if !CodeSuccess.OK() || CodeSuccess.Err() != nil {
		t.Error("success is being treated as an error")
	}
	// Both paging codes are errors here on purpose: a caller that wants them has to
	// look at the code, which is the safer way round.
	for _, e := range []Errno{CodeMoreData, CodeSearchFinished, CodeNotAuthorized} {
		if e.OK() || e.Err() == nil {
			t.Errorf("%s is being treated as success", e)
		}
	}
	if got := CodeMoreData.String(); got != "more data follows" {
		t.Errorf("code 8 is %q", got)
	}
	if got := Errno(77).String(); got != "error code 77" {
		t.Errorf("an unlisted code prints as %q", got)
	}
	var ack Ack
	if err := json.Unmarshal([]byte(`{"ss":"28081102","err":"2"}`), &ack); err != nil {
		t.Fatal(err)
	}
	if ack.Code != CodeInvalidParameter {
		t.Errorf("ack code is %s, want invalid parameter", ack.Code)
	}
}

func TestChannelList(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want []int
	}{
		{`"1;2;5"`, []int{1, 2, 5}},
		{`"1;2;"`, []int{1, 2}}, // seen in the wild
		{`"3"`, []int{3}},
		{`""`, nil},
		{`" 1 ; 2 "`, []int{1, 2}},
	} {
		var got ChannelList
		if err := json.Unmarshal([]byte(tc.in), &got); err != nil {
			t.Errorf("%s: %v", tc.in, err)
			continue
		}
		if len(got) != len(tc.want) {
			t.Errorf("%s decoded to %v, want %v", tc.in, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%s decoded to %v, want %v", tc.in, got, tc.want)
				break
			}
		}
	}
	if err := json.Unmarshal([]byte(`"1;two"`), new(ChannelList)); err == nil {
		t.Error("a non-numeric channel decoded without an error")
	}
	out, err := json.Marshal(ChannelList{1, 2, 5})
	if err != nil || string(out) != `"1;2;5"` {
		t.Errorf("marshalled to %s (%v), want \"1;2;5\"", out, err)
	}
	if got := (ChannelList{4}).String(); got != "4" {
		t.Errorf("String is %q", got)
	}
}

func TestStorageList(t *testing.T) {
	var got StorageList
	if err := json.Unmarshal([]byte(`"sd1;hd1;"`), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "sd1" || got[1] != "hd1" {
		t.Errorf("decoded to %v, want [sd1 hd1]", got)
	}
	if out, err := json.Marshal(got); err != nil || string(out) != `"sd1;hd1"` {
		t.Errorf("marshalled to %s (%v)", out, err)
	}
}

// The document calls fi a list and prints it as a single object, so both have to decode.
func TestFileListForms(t *testing.T) {
	const one = `{"st":"2017-01-11 10:00:00","et":"2017-01-11 10:05:00",` +
		`"chl":"1","ft":"2","fn":"/mnt/sd1/20170111.jpg","fs":"102400"}`

	for name, in := range map[string]string{
		"single object": one,
		"array":         "[" + one + "]",
	} {
		var got FileList
		if err := json.Unmarshal([]byte(in), &got); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if len(got) != 1 {
			t.Errorf("%s decoded to %d files, want 1", name, len(got))
			continue
		}
		f := got[0]
		if f.Name != "/mnt/sd1/20170111.jpg" || f.FileType != FileAlarmRecording {
			t.Errorf("%s: name %q, type %s", name, f.Name, f.FileType)
		}
		if f.Size == nil || *f.Size != 102400 {
			t.Errorf("%s: size %v, want 102400", name, f.Size)
		}
		// The document's own sample leaves the duration out, so absent is normal.
		if f.Duration != nil {
			t.Errorf("%s: duration %v, want nil", name, f.Duration)
		}
		if len(f.Channels) != 1 || f.Channels[0] != 1 {
			t.Errorf("%s: channels %v", name, f.Channels)
		}
	}

	var empty FileList
	if err := json.Unmarshal([]byte(`null`), &empty); err != nil || empty != nil {
		t.Errorf("null decoded to %v (%v), want nil", empty, err)
	}
}

// A search answers with a page of files and code 8 until it answers with code 9 and no
// files at all.
func TestFileSearchPaging(t *testing.T) {
	var page FileSearchAnswer
	if err := json.Unmarshal([]byte(`{"ss":"1","err":"8","fi":[{"fn":"a"}]}`), &page); err != nil {
		t.Fatal(err)
	}
	if page.Code != CodeMoreData || len(page.Files) != 1 {
		t.Errorf("page decoded as %s with %d files", page.Code, len(page.Files))
	}
	var last FileSearchAnswer
	if err := json.Unmarshal([]byte(`{"ss":"1","err":"9"}`), &last); err != nil {
		t.Fatal(err)
	}
	if last.Code != CodeSearchFinished || last.Files != nil {
		t.Errorf("final page decoded as %s with %v", last.Code, last.Files)
	}
}

// The field table calls the offset fo while the sample beside it and the answer both
// write of. Two sources against one, so of is what goes on the wire.
func TestFileTransferOffsetName(t *testing.T) {
	offset := Int64(120)
	out, err := json.Marshal(FileTransferRequest{
		Session:  "28081102",
		Action:   TransferFromDevice,
		Server:   "203.0.113.10:6608",
		FileType: FileAlarmRecording,
		Name:     "/mnt/sd1/20170111.jpg",
		Offset:   &offset,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"of":"120"`) || strings.Contains(string(out), `"fo"`) {
		t.Errorf("request marshalled to %s", out)
	}
	var answer FileTransferAnswer
	if err := json.Unmarshal([]byte(`{"ss":"1","err":"0","of":"120"}`), &answer); err != nil {
		t.Fatal(err)
	}
	if answer.Offset == nil || *answer.Offset != 120 {
		t.Errorf("answer offset is %v, want 120", answer.Offset)
	}
}

// The session is mandatory by the table and missing from the sample printed beside it.
func TestFileNotificationWithoutSession(t *testing.T) {
	var n FileNotification
	if err := json.Unmarshal([]byte(`{"ft":"4","fn":"/mnt/sd1/alarm.jpg"}`), &n); err != nil {
		t.Fatal(err)
	}
	if n.Session != "" || n.FileType != FileAlarmSnapshot || n.Name != "/mnt/sd1/alarm.jpg" {
		t.Errorf("decoded as %+v", n)
	}
}

func TestAckNeedsCode(t *testing.T) {
	for _, in := range []string{`{"ss":"1"}`, `{"ss":"1","err":null}`, `{"ss":"1","err":""}`} {
		var a Ack
		if err := json.Unmarshal([]byte(in), &a); err == nil {
			t.Errorf("%s decoded to %+v, want an error", in, a)
		}
	}
	for _, in := range []string{`{"ss":"1","err":"0"}`, `{"ss":"1","err":0}`} {
		var a Ack
		if err := json.Unmarshal([]byte(in), &a); err != nil || a.Session != "1" || !a.Code.OK() {
			t.Errorf("%s gave %+v, %v", in, a, err)
		}
	}
	var a Ack
	if err := json.Unmarshal([]byte(`{"ss":"1","err":"4"}`), &a); err != nil || a.Code != CodeDeviceBusy {
		t.Errorf("a busy answer gave %+v, %v", a, err)
	}
}
