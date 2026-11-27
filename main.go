package main

import (
	"log"
	"os"

	zero "github.com/wdvxdr1123/ZeroBot"
)

var Config BotConfig

func init() {
	var err error
	Config, err = GetBotConfig()
	if err != nil {
		log.Println("读取配置失败:", err.Error())
		os.Exit(1)
	}
}

func main() {

	log.SetFlags(log.Llongfile | log.Lmicroseconds | log.Ldate)
	coreClient := NewCoreClient(Config.CoreUrl)
	go coreClient.WaitUntilConnected()
	go coreClient.RunSendWorker()
	defer func() {
		if err := coreClient.Close(); err != nil {
			log.Println("关闭Core连接失败:", err.Error())
		}
	}()

	//Bot事务处理端
	zero.OnMessage().
		Handle(func(ctx *zero.Ctx) {
			sendMessage, err := MakeSendCoreMessage(ctx)
			if err != nil {
				log.Println("构造Core消息失败:", err.Error())
				return
			}
			if len(sendMessage) == 0 {
				return
			}

			if err := coreClient.Enqueue(sendMessage); err != nil {
				log.Println("Core消息入队失败:", err.Error())
				//ctx.SendChain(message.Text("发送数据到Core服务器错误"))
			}
		})
	zero.Run(&zero.Config{
		NickName:      []string{"GSUID"},
		CommandPrefix: Config.CommandPrefix,
		SuperUsers:    Config.SuperUsers,
		Driver: []zero.Driver{
			// 正向 WS
			//driver.NewWebSocketClient(Config.ConnectGoCqUrl, Config.ConnectGoCqAccToken),
			// 反向 WS
			//driver.NewWebSocketServer(16, "ws://127.0.0.1:6701", ""),
			IsPositiveConnections(Config.ConnectGoIsClient, Config),
		},
	})
	ReadAndSendMessage(coreClient)
}
