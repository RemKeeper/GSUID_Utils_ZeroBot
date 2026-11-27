package main

import (
	"encoding/json"
	"strings"
	"testing"

	zero "github.com/wdvxdr1123/ZeroBot"
	"github.com/wdvxdr1123/ZeroBot/message"
)

func TestOneBotAtBecomesCoreAt(t *testing.T) {
	got := convertOneBotMessage(message.Message{
		message.At(10001),
		message.Text(" 帮助"),
	})
	if len(got) != 2 {
		t.Fatalf("len(content) = %d, want 2", len(got))
	}
	if got[0].Type != "at" || got[0].Data != "10001" {
		t.Fatalf("at segment = %#v", got[0])
	}
	if got[1].Type != "text" || got[1].Data != " 帮助" {
		t.Fatalf("text segment = %#v", got[1])
	}
}

func TestRawMessageKeepsAtBot(t *testing.T) {
	for name, native := range map[string]string{
		"array":  `[{"type":"at","data":{"qq":"3864933651"}},{"type":"text","data":{"text":" 早上好"}}]`,
		"cqcode": `"[CQ:at,qq=3864933651] 早上好"`,
	} {
		ctx := &zero.Ctx{Event: &zero.Event{
			NativeMessage: json.RawMessage(native),
			Message:       message.Message{message.Text("早上好")},
		}}
		got := convertOneBotMessage(rawEventMessage(ctx))
		if len(got) != 2 || got[0].Type != "at" || got[0].Data != "3864933651" {
			t.Fatalf("%s: content = %#v", name, got)
		}
	}
}

func TestCoreHeaderAcceptsNumbers(t *testing.T) {
	incoming, err := ParseCoreMessage([]byte(`{
		"bot_id":"zerobot","bot_self_id":3864933651,"msg_id":null,
		"target_type":"group","target_id":904536582,"echo":null,
		"content":[{"type":"text","data":"推送"}]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if incoming.TargetId != "904536582" || incoming.BotSelfId != "3864933651" || incoming.MsgId != "" || incoming.Echo != "" {
		t.Fatalf("header = %#v", incoming)
	}
}

func TestOwnPlatform(t *testing.T) {
	for id, want := range map[string]bool{"": true, "zerobot": true, "zerobot:1": true, "onebot": false, "qqgroup": false} {
		if isOwnPlatform(id) != want {
			t.Fatalf("isOwnPlatform(%q) != %v", id, want)
		}
	}
}

func TestOneBotReplyKeepsAtOrder(t *testing.T) {
	got := convertOneBotMessage(message.Message{
		message.Reply("9988"),
		message.At(10001),
		message.Text("在吗"),
	})
	if len(got) != 3 {
		t.Fatalf("len(content) = %d, want 3", len(got))
	}
	if got[0].Type != "reply_id" || got[0].Data != "9988" {
		t.Fatalf("reply segment = %#v", got[0])
	}
	if got[1].Type != "at" || got[1].Data != "10001" {
		t.Fatalf("at segment = %#v", got[1])
	}
	if got[2].Type != "text" || got[2].Data != "在吗" {
		t.Fatalf("text segment = %#v", got[2])
	}
}

func TestOneBotImagePrefersURL(t *testing.T) {
	got := convertOneBotMessage(message.Message{{
		Type: "image",
		Data: map[string]string{
			"file": "abc.image",
			"url":  "https://example.com/a.jpg",
		},
	}})
	if len(got) != 1 || got[0].Type != "image" || got[0].Data != "https://example.com/a.jpg" {
		t.Fatalf("image segment = %#v", got)
	}
}

func TestOneBotAtAll(t *testing.T) {
	got := convertOneBotMessage(message.Message{message.AtAll()})
	if len(got) != 1 || got[0].Type != "at" || got[0].Data != "all" {
		t.Fatalf("at all = %#v", got)
	}
}

func TestInboundJSONUsesCoreAtShape(t *testing.T) {
	encoded, err := json.Marshal(MessageReceive{
		Bot_id:      "zerobot",
		Bot_self_id: "10001",
		Msg_id:      "55",
		User_type:   "group",
		Group_id:    "20002",
		User_id:     "30003",
		Sender:      map[string]string{"nickname": "小明"},
		User_pm:     6,
		Content: convertOneBotMessage(message.Message{
			message.At(10001),
			message.Text("帮助"),
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	text := string(encoded)
	if !strings.Contains(text, `"type":"at"`) || !strings.Contains(text, `"data":"10001"`) {
		t.Fatalf("at was not encoded as a core segment: %s", text)
	}
	if strings.Contains(text, "[CQ:at") {
		t.Fatalf("at leaked into text: %s", text)
	}
	if !strings.Contains(text, `"nickname":"小明"`) {
		t.Fatalf("sender was dropped: %s", text)
	}
}

func TestCoreAtTextAndImageStayTogether(t *testing.T) {
	raw := []byte(`{
		"bot_id":"zerobot",
		"bot_self_id":"10001",
		"target_type":"group",
		"target_id":"20002",
		"echo":"7",
		"content":[
			{"type":"at","data":"30003"},
			{"type":"text","data":"你好"},
			{"type":"image","data":"link://https://example.com/a.png"},
			{"type":"group","data":"20002"}
		]
	}`)
	incoming, err := ParseCoreMessage(raw)
	if err != nil {
		t.Fatal(err)
	}
	if incoming.Echo != "7" || incoming.BotSelfId != "10001" {
		t.Fatalf("header = %#v", incoming)
	}
	steps := buildOutbound(incoming.Content)
	if len(steps) != 1 || steps[0].Kind != "message" {
		t.Fatalf("steps = %#v", steps)
	}
	got := steps[0].Message
	want := message.Message{
		message.At(30003),
		message.Text("你好"),
		message.Image("https://example.com/a.png"),
	}
	if got.String() != want.String() {
		t.Fatalf("message = %s, want %s", got.String(), want.String())
	}
}

func TestCoreFileRecordAndForward(t *testing.T) {
	steps := buildOutbound([]Message{
		{Type: "file", Data: "报告.pdf|aGVsbG8="},
		{Type: "record", Data: "base64://AAAA"},
		{Type: "node", Data: []interface{}{
			map[string]interface{}{"type": "text", "data": "第一行"},
			map[string]interface{}{"type": "image", "data": "file:///D:/pic.png"},
		}},
	})
	if len(steps) != 2 {
		t.Fatalf("len(steps) = %d, want 2", len(steps))
	}
	if steps[0].Kind != "message" || len(steps[0].Message) != 2 {
		t.Fatalf("chat = %#v", steps[0].Message)
	}
	if steps[0].Message[0].Data["file"] != "base64://aGVsbG8=" || steps[0].Message[0].Data["name"] != "报告.pdf" {
		t.Fatalf("file = %#v", steps[0].Message[0])
	}
	if steps[0].Message[1].Type != "record" || steps[0].Message[1].Data["file"] != "base64://AAAA" {
		t.Fatalf("record = %#v", steps[0].Message[1])
	}
	if steps[1].Kind != "forward" {
		t.Fatalf("forward kind = %s", steps[1].Kind)
	}
	content := steps[1].Message[0].Data["content"]
	if !strings.Contains(content, "第一行") || !strings.Contains(content, "file=file:///D:/pic.png") {
		t.Fatalf("forward content = %s", content)
	}
}

func TestCoreControlSegments(t *testing.T) {
	steps := buildOutbound([]Message{
		{Type: "log_WARNING", Data: "连接抖动"},
		{Type: "excute_delete_message", Data: map[string]interface{}{"message_id": "42"}},
		{Type: "excute_ban_user", Data: map[string]interface{}{
			"user_id":  "30003",
			"group_id": "20002",
			"duration": float64(60),
		}},
		{Type: "buttons", Data: []interface{}{
			map[string]interface{}{"text": "签到", "data": "签到"},
			[]interface{}{map[string]interface{}{"text": "帮助"}},
		}},
	})
	if len(steps) != 4 {
		t.Fatalf("len(steps) = %d, want 4: %#v", len(steps), steps)
	}
	if steps[0].Kind != "log" || steps[0].LogLevel != "WARNING" || steps[0].LogText != "连接抖动" {
		t.Fatalf("log = %#v", steps[0])
	}
	if steps[1].Kind != "delete" || steps[1].MsgID != "42" {
		t.Fatalf("delete = %#v", steps[1])
	}
	if steps[2].Kind != "ban" || steps[2].UserID != 30003 || steps[2].GroupID != 20002 || steps[2].Duration != 60 {
		t.Fatalf("ban = %#v", steps[2])
	}
	if steps[3].Kind != "message" || steps[3].Message.String() != "签到\n帮助" {
		t.Fatalf("buttons = %s", steps[3].Message.String())
	}
}

func TestDirectChatDropsAt(t *testing.T) {
	msg := dropDirectAt("direct", message.Message{
		message.At(30003),
		message.Text("私聊内容"),
	})
	if msg.String() != "私聊内容" {
		t.Fatalf("direct message = %s", msg.String())
	}
}

func TestRecallReceiptShape(t *testing.T) {
	encoded, err := json.Marshal(MessageReceive{
		Bot_id:      "zerobot",
		Bot_self_id: "10001",
		User_type:   "group",
		User_pm:     6,
		Content: []Message{{
			Type: "recall_message_id",
			Data: map[string]interface{}{"echo": "7", "id": "88"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]interface{}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	content, ok := decoded["content"].([]interface{})
	if !ok || len(content) != 1 {
		t.Fatalf("content = %#v", decoded["content"])
	}
	segment := content[0].(map[string]interface{})
	if segment["type"] != "recall_message_id" {
		t.Fatalf("segment = %#v", segment)
	}
	data := segment["data"].(map[string]interface{})
	if data["echo"] != "7" || data["id"] != "88" {
		t.Fatalf("receipt data = %#v", data)
	}
}
