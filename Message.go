package main

import (
	"encoding/json"
	"log"
	"strconv"

	"github.com/tidwall/gjson"
	zero "github.com/wdvxdr1123/ZeroBot"
	"github.com/wdvxdr1123/ZeroBot/message"
)

func MakeSendCoreMessage(ctx *zero.Ctx) ([]byte, error) {
	if ctx == nil || ctx.Event == nil {
		return nil, nil
	}
	content := convertOneBotMessage(rawEventMessage(ctx))
	if len(content) == 0 {
		return nil, nil
	}
	report := MessageReceive{
		Bot_id:      coreBotID,
		Bot_self_id: selfID(ctx),
		Msg_id:      eventMessageID(ctx),
		User_type:   CheckMessageType(ctx),
		Group_id:    GroupIsExit(strconv.FormatInt(ctx.Event.GroupID, 10)),
		User_id:     strconv.FormatInt(ctx.Event.UserID, 10),
		Sender:      eventSender(ctx),
		User_pm:     CheckUserPermission(ctx),
		Content:     content,
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		return nil, err
	}
	return encoded, nil
}

func ReadAndSendMessage(coreClient *CoreClient) {
	for {
		payload, err := coreClient.ReadMessage()
		if err != nil {
			log.Println(err.Error())
			continue
		}
		incoming, err := ParseCoreMessage(payload)
		if err != nil {
			log.Println(err.Error())
			continue
		}
		deliverCoreMessage(coreClient, incoming)
	}
}

func deliverCoreMessage(coreClient *CoreClient, incoming CoreReceiveMessage) {
	if !isOwnPlatform(incoming.BotId) {
		log.Printf("忽略发往其他平台的Core消息, bot_id=%s", incoming.BotId)
		return
	}
	if len(incoming.Content) == 0 {
		log.Println("Core消息内容为空")
		return
	}
	steps := buildOutbound(incoming.Content)
	if len(steps) == 0 {
		acknowledge(coreClient, incoming, incoming.BotSelfId, nil)
		return
	}
	if onlyLogs(steps) {
		writeCoreLogs(steps)
		return
	}

	targetID, targetErr := strconv.ParseInt(incoming.TargetId, 10, 64)
	if needsChatTarget(steps) && targetErr != nil {
		log.Println("Core目标ID无效:", incoming.TargetId)
		acknowledge(coreClient, incoming, incoming.BotSelfId, nil)
		return
	}

	wantSelf := incoming.BotSelfId
	if wantSelf == "0" {
		wantSelf = ""
	}
	matched := false
	zero.RangeBot(func(id int64, ctx *zero.Ctx) bool {
		if wantSelf != "" && strconv.FormatInt(id, 10) != wantSelf {
			return true
		}
		matched = true
		ids := applyOutboundSteps(ctx, incoming.TargetType, targetID, steps)
		acknowledge(coreClient, incoming, strconv.FormatInt(id, 10), ids)
		return false
	})
	if !matched {
		log.Printf("没有匹配的OneBot连接, bot_self_id=%s", incoming.BotSelfId)
		acknowledge(coreClient, incoming, incoming.BotSelfId, nil)
	}
}

func acknowledge(coreClient *CoreClient, incoming CoreReceiveMessage, botSelfID string, ids []string) {
	if incoming.Echo == "" || coreClient == nil {
		return
	}
	if err := coreClient.sendRecallReceipt(botSelfID, incoming.Echo, ids); err != nil {
		log.Println("Core回执入队失败:", err.Error())
	}
}

func needsChatTarget(steps []outboundStep) bool {
	for _, step := range steps {
		if step.Kind == "message" || step.Kind == "forward" {
			return true
		}
	}
	return false
}

func writeCoreLogs(steps []outboundStep) {
	for _, step := range steps {
		if step.Kind == "log" {
			log.Printf("Core %s: %s", step.LogLevel, step.LogText)
		}
	}
}

func applyOutboundSteps(ctx *zero.Ctx, targetType string, targetID int64, steps []outboundStep) []string {
	ids := make([]string, 0, len(steps))
	for _, step := range steps {
		switch step.Kind {
		case "log":
			log.Printf("Core %s: %s", step.LogLevel, step.LogText)
		case "delete":
			if step.MsgID == "" {
				log.Println("Core撤回消息缺少message_id")
				continue
			}
			ctx.DeleteMessage(messageIDParam(step.MsgID))
		case "ban":
			if step.GroupID == 0 || step.UserID == 0 {
				log.Println("Core禁言参数不完整")
				continue
			}
			ctx.SetGroupBan(step.GroupID, step.UserID, step.Duration)
		case "message":
			if id := sendChat(ctx, targetType, targetID, step.Message); id != 0 {
				ids = append(ids, strconv.FormatInt(id, 10))
			}
		case "forward":
			if id := sendForward(ctx, targetType, targetID, step.Message); id != "" {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

func sendChat(ctx *zero.Ctx, targetType string, targetID int64, msg message.Message) int64 {
	msg = dropDirectAt(targetType, msg)
	if len(msg) == 0 || targetID == 0 {
		return 0
	}
	if targetType == "group" {
		return ctx.SendGroupMessage(targetID, msg)
	}
	return ctx.SendPrivateMessage(targetID, msg)
}

func sendForward(ctx *zero.Ctx, targetType string, targetID int64, msg message.Message) string {
	if len(msg) == 0 || targetID == 0 {
		return ""
	}
	var result gjson.Result
	if targetType == "group" {
		result = ctx.SendGroupForwardMessage(targetID, msg)
	} else {
		result = ctx.SendPrivateForwardMessage(targetID, msg)
	}
	return forwardMessageID(result)
}
