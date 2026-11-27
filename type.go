package main

import "encoding/json"

// coreBotID 是本适配器在 core 中的平台名，core 主动推送时按它区分目标适配器。
const coreBotID = "zerobot"

type BotConfig struct {
	CoreUrl             string  `description:"连接Core的Url"`
	CommandPrefix       string  `default:"/" description:"命令前缀"`
	SuperUsers          []int64 `description:"管理员的QQ号"`
	ConnectGoIsClient   bool    `description:"是否以正向Ws的连接模式连接go-cqhttp"`
	ConnectGoCqUrl      string  `description:"连接go-cqhttp的Url"`
	ConnectWaitn        int     `default:"16"`
	ConnectGoCqAccToken string  `description:"连接go-cqhttp的AccessToken"`
}

type Message struct {
	Type string      `default:"" json:"type"`
	Data interface{} `default:"" json:"data"`
}

type MessageReceive struct {
	Bot_id      string            `default:"zerobot" json:"bot_id"`                                          //Bot适配器类型，如onebot
	Bot_self_id string            `default:"" json:"bot_self_id"`                                            //Bot自身的QQ号
	Msg_id      string            `default:"" json:"msg_id"`                                                 //接受的消息id
	User_type   string            `default:"group" enum:"group,direct,channel,sub_channel" json:"user_type"` //消息类型 对应 群聊 私聊 频道 ？(未知)
	Group_id    string            `default:"" json:"group_id"`                                               //当消息类型为群聊消息时,此处应为群号
	User_id     string            `default:"" json:"user_id"`                                                //发送者QQ号
	Sender      map[string]string `json:"sender,omitempty"`                                                  //发送者昵称、群名片、身份
	User_pm     int               `default:"3" json:"user_pm"`                                               //用户权限等级，1为超级管理员，2为群主，3为群管理，6为普通用户
	Content     []Message         `default:"" json:"content"`
}

type CoreReceiveMessage struct {
	BotId      string    `json:"bot_id"`
	BotSelfId  string    `json:"bot_self_id"`
	MsgId      string    `json:"msg_id"`
	TargetType string    `json:"target_type"`
	TargetId   string    `json:"target_id"`
	Content    []Message `json:"content"`
	Echo       string    `json:"echo,omitempty"`
}

// core 的 MessageSend 是 msgspec Struct，构造时不校验类型；插件传 int 的 target_id 会原样编码成数字，
// None 会编码成 null，所以头部字段按任意 JSON 标量解析。
func (m *CoreReceiveMessage) UnmarshalJSON(data []byte) error {
	var raw struct {
		BotId      interface{} `json:"bot_id"`
		BotSelfId  interface{} `json:"bot_self_id"`
		MsgId      interface{} `json:"msg_id"`
		TargetType interface{} `json:"target_type"`
		TargetId   interface{} `json:"target_id"`
		Content    []Message   `json:"content"`
		Echo       interface{} `json:"echo"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*m = CoreReceiveMessage{
		BotId:      asString(raw.BotId),
		BotSelfId:  asString(raw.BotSelfId),
		MsgId:      asString(raw.MsgId),
		TargetType: asString(raw.TargetType),
		TargetId:   asString(raw.TargetId),
		Content:    raw.Content,
		Echo:       asString(raw.Echo),
	}
	return nil
}
