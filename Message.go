package main

import (
	"encoding/json"
	"log"
	"strconv"
	"strings"

	zero "github.com/wdvxdr1123/ZeroBot"
	"github.com/wdvxdr1123/ZeroBot/message"
)

func MakeSendCoreMessage(ctx *zero.Ctx) ([]byte, error) {
	MessageReport := MessageReceive{
		Bot_id:      "zerobot",
		Bot_self_id: ctx.GetLoginInfo().Get("user_id").Raw,
		Msg_id:      strconv.FormatInt(message.NewMessageIDFromInteger(ctx.Event.MessageID.(int64)).ID(), 10),
		User_type:   CheckMessageType(ctx),
		Group_id:    GroupIsExit(strconv.FormatInt(ctx.Event.GroupID, 10)),
		User_id:     strconv.FormatInt(ctx.Event.UserID, 10),
		User_pm:     CheckUserPermission(ctx),
		Content: []Message{
			{
				Type: "text",
				Data: strings.Replace(ctx.MessageString(), "&amp;", "&", -1),
			},
		},
	}
	marshal, err := json.Marshal(MessageReport)
	if err != nil {
		return nil, err
	}
	return marshal, nil
}

func ReadAndSendMessage(coreClient *CoreClient) {
	for {
		p, err := coreClient.ReadMessage()
		if err != nil {
			log.Println(err.Error())
			continue
		}
		messageStruct, err := ParseCoreMessage(p)
		if err != nil {
			log.Println(err.Error())
			continue
		}
		if len(messageStruct.Content) == 0 {
			log.Println("Core消息内容为空")
			continue
		}
		if messageStruct.Content[0].Type == "log_INFO" {
			log.Println(messageStruct.Content)
		} else {
			zero.RangeBot(func(id int64, Ctx *zero.Ctx) bool {
				parseInt, err := strconv.ParseInt(messageStruct.TargetId, 10, 64)
				if err != nil {
					log.Println(err.Error())
					return false
				}
				switch messageStruct.Content[0].Type {
				case "text":
					data, ok := messageStruct.Content[0].Data.(string)
					if !ok {
						log.Println("Core文本消息格式错误")
						return false
					}
					if messageStruct.TargetType == "group" {
						Ctx.SendGroupMessage(parseInt, message.Text(data))
					} else {
						Ctx.SendPrivateMessage(parseInt, message.Text(data))
					}
				case "image":
					data, ok := messageStruct.Content[0].Data.(string)
					if !ok {
						log.Println("Core图片消息格式错误")
						return false
					}
					if messageStruct.TargetType == "group" {
						Ctx.SendGroupMessage(parseInt, message.Image(data))
					} else {
						Ctx.SendPrivateMessage(parseInt, message.Image(data))
					}
				case "node":
					data, ok := messageStruct.Content[0].Data.([]interface{})
					if !ok {
						log.Println("Core合并转发消息格式错误")
						return false
					}
					if messageStruct.TargetType == "group" {
						Ctx.SendGroupForwardMessage(parseInt, fakeforwardnodemessage(data))
					} else {
						Ctx.SendPrivateForwardMessage(parseInt, fakeforwardnodemessage(data))
					}
				default:
					log.Println("不支持的Core消息类型:", messageStruct.Content[0].Type)
				}
				return true
			})
		}

	}
}

// 此处代码由 @Jiang-Red 编写，感谢江林大佬
// https://github.com/Jiang-Red
func fakeforwardnodemessage(parsedata []interface{}) message.Message {
	msg := make(message.Message, len(parsedata))
	for i, v := range parsedata {
		m, ok := v.(map[string]interface{})
		if !ok {
			continue
		}
		switch m["type"] {
		case "text":
			msg[i] = message.CustomNode("GSUID", 2854196310, m["data"])
		case "image":
			data, ok := m["data"].(string)
			if !ok {
				continue
			}
			msg[i] = message.CustomNode("GSUID", 2854196310, message.Message{message.Image(data)})
		}
	}
	return msg
}
