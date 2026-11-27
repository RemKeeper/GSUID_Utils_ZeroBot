package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
	zero "github.com/wdvxdr1123/ZeroBot"
	"github.com/wdvxdr1123/ZeroBot/message"
)

// outboundStep 是 core 出站帧拆开后的一步。
// core 一帧里会混放 @、文本、图片，也会夹带 group / log / 撤回 / 禁言这类控制段。
type outboundStep struct {
	Kind     string
	Message  message.Message
	LogLevel string
	LogText  string
	MsgID    string
	GroupID  int64
	UserID   int64
	Duration int64
}

// rawEventMessage 重新解析 OneBot 原始 message。
// ZeroBot 预处理会删掉 @机器人 的段、剥掉句首昵称，而 core 要靠 at 段等于 bot_self_id 来判定 is_tome。
func rawEventMessage(ctx *zero.Ctx) message.Message {
	if len(ctx.Event.NativeMessage) > 0 {
		if msg := message.ParseMessage(ctx.Event.NativeMessage); len(msg) > 0 {
			return msg
		}
	}
	return ctx.Event.Message
}

func isOwnPlatform(botID string) bool {
	botID, _, _ = strings.Cut(botID, ":")
	return botID == "" || botID == coreBotID
}

func convertOneBotMessage(msg message.Message) []Message {
	content := make([]Message, 0, len(msg))
	for _, seg := range msg {
		switch seg.Type {
		case "text":
			text := seg.Data["text"]
			if text == "" {
				continue
			}
			content = append(content, Message{Type: "text", Data: text})
		case "at":
			qq := seg.Data["qq"]
			if qq == "" {
				qq = seg.Data["user_id"]
			}
			if qq == "" {
				continue
			}
			content = append(content, Message{Type: "at", Data: qq})
		case "reply":
			id := seg.Data["id"]
			if id == "" {
				continue
			}
			content = append(content, Message{Type: "reply_id", Data: id})
		case "image":
			ref := oneBotMediaRef(seg.Data)
			if ref == "" {
				continue
			}
			content = append(content, Message{Type: "image", Data: ref})
		case "record":
			ref := oneBotMediaRef(seg.Data)
			if ref == "" {
				continue
			}
			content = append(content, Message{Type: "record", Data: ref})
		case "video":
			ref := oneBotMediaRef(seg.Data)
			if ref == "" {
				continue
			}
			content = append(content, Message{Type: "video", Data: ref})
		case "file":
			name := seg.Data["name"]
			if name == "" {
				name = "file"
			}
			payload := seg.Data["url"]
			if payload == "" {
				payload = seg.Data["file"]
			}
			if payload == "" {
				continue
			}
			if strings.HasPrefix(payload, "http://") || strings.HasPrefix(payload, "https://") {
				payload = "link://" + payload
			}
			content = append(content, Message{Type: "file", Data: name + "|" + payload})
		case "face":
			if seg.Data["id"] == "" {
				continue
			}
			content = append(content, Message{Type: "face", Data: seg.Data["id"]})
		default:
			log.Println("未转换的OneBot消息段:", seg.Type)
		}
	}
	return content
}

func oneBotMediaRef(data map[string]string) string {
	if url := data["url"]; strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "base64://") {
		return url
	}
	file := data["file"]
	if file == "" {
		file = data["url"]
	}
	return file
}

func buildOutbound(content []Message) []outboundStep {
	steps := make([]outboundStep, 0, len(content))
	var chat message.Message
	flush := func() {
		if len(chat) == 0 {
			return
		}
		steps = append(steps, outboundStep{Kind: "message", Message: chat})
		chat = nil
	}

	for _, seg := range content {
		switch seg.Type {
		case "", "group", "image_size", "template_buttons":
			continue
		case "node":
			flush()
			if fwd := coreNodeMessage(seg.Data); len(fwd) > 0 {
				steps = append(steps, outboundStep{Kind: "forward", Message: fwd})
			}
		case "excute_delete_message":
			flush()
			steps = append(steps, outboundStep{Kind: "delete", MsgID: mapField(seg.Data, "message_id")})
		case "excute_ban_user":
			flush()
			steps = append(steps, banStep(seg.Data))
		default:
			if strings.HasPrefix(seg.Type, "log_") {
				flush()
				steps = append(steps, outboundStep{
					Kind:     "log",
					LogLevel: strings.TrimPrefix(seg.Type, "log_"),
					LogText:  asString(seg.Data),
				})
				continue
			}
			segs, known := coreSegmentToOneBot(seg)
			if !known {
				log.Println("不支持的Core消息类型:", seg.Type)
				continue
			}
			chat = append(chat, segs...)
		}
	}
	flush()
	return steps
}

func coreSegmentToOneBot(seg Message) (message.Message, bool) {
	switch seg.Type {
	case "text":
		text := asString(seg.Data)
		if text == "" {
			return nil, true
		}
		return message.Message{message.Text(text)}, true
	case "at":
		qq := asString(seg.Data)
		if qq == "all" {
			return message.Message{message.AtAll()}, true
		}
		if qq == "" {
			return nil, true
		}
		id, err := strconv.ParseInt(qq, 10, 64)
		if err != nil || id == 0 {
			return nil, true
		}
		return message.Message{message.At(id)}, true
	case "image":
		ref := normalizeMediaRef(asString(seg.Data))
		if ref == "" {
			return nil, true
		}
		return message.Message{message.Image(ref)}, true
	case "record":
		ref := normalizeMediaRef(asString(seg.Data))
		if ref == "" {
			return nil, true
		}
		return message.Message{message.Record(ref)}, true
	case "video":
		ref := normalizeMediaRef(asString(seg.Data))
		if ref == "" {
			return nil, true
		}
		return message.Message{message.Video(ref)}, true
	case "file":
		name, payload, ok := splitFileData(asString(seg.Data))
		if !ok {
			return nil, true
		}
		return message.Message{message.File(payload, name)}, true
	case "reply", "reply_id":
		id := replyID(seg.Data)
		if id == "" {
			return nil, true
		}
		return message.Message{message.Reply(id)}, true
	case "face":
		id, err := strconv.Atoi(asString(seg.Data))
		if err != nil {
			return nil, true
		}
		return message.Message{message.Face(id)}, true
	case "markdown":
		text := asString(seg.Data)
		if strings.TrimSpace(text) == "" {
			return nil, true
		}
		return message.Message{message.Text(text)}, true
	case "template_markdown":
		text := templateMarkdownText(seg.Data)
		if text == "" {
			return nil, true
		}
		return message.Message{message.Text(text)}, true
	case "buttons":
		text := buttonsText(seg.Data)
		if text == "" {
			return nil, true
		}
		return message.Message{message.Text(text)}, true
	case "card", "ark":
		text := cardText(seg.Data)
		if text == "" {
			return nil, true
		}
		return message.Message{message.Text(text)}, true
	default:
		return nil, false
	}
}

func coreNodeMessage(data interface{}) message.Message {
	var content message.Message
	for _, item := range asList(data) {
		content = append(content, nodeItemSegments(item)...)
	}
	if len(content) == 0 {
		return nil
	}
	return message.Message{message.CustomNode("GSUID", 2854196310, content)}
}

func nodeItemSegments(item interface{}) message.Message {
	fields, ok := item.(map[string]interface{})
	if !ok {
		return nil
	}
	seg := Message{Type: asString(fields["type"]), Data: fields["data"]}
	if seg.Type == "node" {
		var nested message.Message
		for _, child := range asList(seg.Data) {
			nested = append(nested, nodeItemSegments(child)...)
		}
		return nested
	}
	segs, _ := coreSegmentToOneBot(seg)
	return segs
}

func banStep(data interface{}) outboundStep {
	step := outboundStep{Kind: "ban"}
	fields, ok := data.(map[string]interface{})
	if !ok {
		return step
	}
	step.GroupID, _ = asInt64(fields["group_id"])
	step.UserID, _ = asInt64(fields["user_id"])
	step.Duration, _ = asInt64(fields["duration"])
	return step
}

func replyID(data interface{}) string {
	id := asString(data)
	if id == "" {
		id = mapField(data, "id")
	}
	if id == "" {
		id = mapField(data, "message_id")
	}
	if id == "" || strings.ContainsAny(id, " \n\t") || len(id) > 64 {
		return ""
	}
	return id
}

func splitFileData(data string) (string, string, bool) {
	name, payload, ok := strings.Cut(data, "|")
	if !ok || name == "" || payload == "" {
		return "", "", false
	}
	return name, normalizeFilePayload(payload), true
}

// OneBot v11 的 file 参数本身就认 file:/// 绝对路径 URI，原样透传；去掉前缀后 go-cqhttp 会当成缓存文件名。
func normalizeMediaRef(data string) string {
	return strings.TrimPrefix(data, "link://")
}

func normalizeFilePayload(payload string) string {
	switch {
	case strings.HasPrefix(payload, "link://"):
		return strings.TrimPrefix(payload, "link://")
	case strings.HasPrefix(payload, "file://"),
		strings.HasPrefix(payload, "base64://"),
		strings.HasPrefix(payload, "http://"),
		strings.HasPrefix(payload, "https://"):
		return payload
	default:
		return "base64://" + payload
	}
}

func buttonsText(data interface{}) string {
	lines := make([]string, 0)
	collectButtons(data, &lines)
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n")
}

func collectButtons(data interface{}, lines *[]string) {
	switch value := data.(type) {
	case []interface{}:
		for _, item := range value {
			collectButtons(item, lines)
		}
	case map[string]interface{}:
		text := asString(value["text"])
		if text == "" {
			text = asString(value["data"])
		}
		if text != "" {
			*lines = append(*lines, text)
		}
	case string:
		if value != "" {
			*lines = append(*lines, value)
		}
	}
}

func templateMarkdownText(data interface{}) string {
	fields, ok := data.(map[string]interface{})
	if !ok {
		return asString(data)
	}
	para, ok := fields["para"].(map[string]interface{})
	if !ok || len(para) == 0 {
		return ""
	}
	parts := make([]string, 0, len(para))
	for key, value := range para {
		parts = append(parts, key+": "+asString(value))
	}
	sort.Strings(parts)
	return strings.Join(parts, "\n")
}

func cardText(data interface{}) string {
	fields, ok := data.(map[string]interface{})
	if !ok {
		return asString(data)
	}
	if content, exists := fields["content"]; exists {
		if text := asString(content); text != "" {
			return text
		}
		encoded, err := json.Marshal(content)
		if err == nil {
			return string(encoded)
		}
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return ""
	}
	return string(encoded)
}

func asList(data interface{}) []interface{} {
	switch value := data.(type) {
	case []interface{}:
		return value
	case []Message:
		items := make([]interface{}, 0, len(value))
		for _, item := range value {
			items = append(items, map[string]interface{}{
				"type": item.Type,
				"data": item.Data,
			})
		}
		return items
	default:
		return nil
	}
}

func mapField(data interface{}, key string) string {
	fields, ok := data.(map[string]interface{})
	if !ok {
		return ""
	}
	return asString(fields[key])
}

func asString(value interface{}) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		if typed == math.Trunc(typed) {
			return strconv.FormatInt(int64(typed), 10)
		}
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case json.Number:
		return typed.String()
	default:
		return ""
	}
}

func asInt64(value interface{}) (int64, bool) {
	switch typed := value.(type) {
	case float64:
		return int64(typed), true
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case string:
		parsed, err := strconv.ParseInt(typed, 10, 64)
		return parsed, err == nil
	case json.Number:
		parsed, err := typed.Int64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func onlyLogs(steps []outboundStep) bool {
	if len(steps) == 0 {
		return false
	}
	for _, step := range steps {
		if step.Kind != "log" {
			return false
		}
	}
	return true
}

func dropDirectAt(targetType string, msg message.Message) message.Message {
	if targetType != "direct" {
		return msg
	}
	kept := make(message.Message, 0, len(msg))
	for _, seg := range msg {
		if seg.Type == "at" {
			continue
		}
		kept = append(kept, seg)
	}
	return kept
}

func messageIDParam(id string) interface{} {
	if parsed, err := strconv.ParseInt(id, 10, 64); err == nil {
		return parsed
	}
	return id
}

func forwardMessageID(result gjson.Result) string {
	id := result.Get("message_id")
	if !id.Exists() {
		return ""
	}
	text := id.String()
	if text == "" || text == "0" {
		return ""
	}
	return text
}

func eventMessageID(ctx *zero.Ctx) string {
	if ctx == nil || ctx.Event == nil || ctx.Event.MessageID == nil {
		return ""
	}
	switch id := ctx.Event.MessageID.(type) {
	case int64:
		return strconv.FormatInt(id, 10)
	case int:
		return strconv.Itoa(id)
	case float64:
		return strconv.FormatInt(int64(id), 10)
	case string:
		return id
	case json.Number:
		return id.String()
	default:
		return fmt.Sprint(id)
	}
}

func selfID(ctx *zero.Ctx) string {
	if ctx != nil && ctx.Event != nil && ctx.Event.SelfID > 0 {
		return strconv.FormatInt(ctx.Event.SelfID, 10)
	}
	if ctx == nil {
		return ""
	}
	id := ctx.GetLoginInfo().Get("user_id")
	if id.Exists() {
		return id.String()
	}
	return ""
}

func eventSender(ctx *zero.Ctx) map[string]string {
	if ctx == nil || ctx.Event == nil || ctx.Event.Sender == nil {
		return nil
	}
	sender := ctx.Event.Sender
	out := make(map[string]string)
	if ctx.Event.UserID > 0 {
		uid := strconv.FormatInt(ctx.Event.UserID, 10)
		out["user_id"] = uid
		out["avatar"] = "https://q1.qlogo.cn/g?b=qq&nk=" + uid + "&s=640"
	}
	if sender.NickName != "" {
		out["nickname"] = sender.NickName
	}
	if sender.Card != "" {
		out["card"] = sender.Card
	}
	if sender.Role != "" {
		out["role"] = sender.Role
	}
	if sender.Title != "" {
		out["title"] = sender.Title
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (c *CoreClient) sendRecallReceipt(botSelfID, echo string, ids []string) error {
	var idValue interface{}
	switch len(ids) {
	case 0:
		idValue = nil
	case 1:
		idValue = ids[0]
	default:
		idValue = ids
	}
	payload := MessageReceive{
		Bot_id:      coreBotID,
		Bot_self_id: botSelfID,
		User_type:   "group",
		User_pm:     6,
		Content: []Message{{
			Type: "recall_message_id",
			Data: map[string]interface{}{
				"echo": echo,
				"id":   idValue,
			},
		}},
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return c.Enqueue(encoded)
}
