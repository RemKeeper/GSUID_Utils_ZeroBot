package main

import (
	"errors"
	"log"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	coreSendQueueSize = 256
	coreWriteWait     = 10 * time.Second
	corePongWait      = 60 * time.Second
	corePingPeriod    = 45 * time.Second
	coreMinRetryWait  = 2 * time.Second
	coreMaxRetryWait  = 30 * time.Second
)

func ConnectCore(CoreUrl string) (*websocket.Conn, error) {
	conn, _, err := websocket.DefaultDialer.Dial(CoreUrl, nil)
	if err != nil {
		return nil, err
	}
	return conn, err
}

func SendWsMessage(SendMessage []byte, Conn *websocket.Conn) error {
	if err := Conn.SetWriteDeadline(time.Now().Add(coreWriteWait)); err != nil {
		return err
	}
	err := Conn.WriteMessage(websocket.BinaryMessage, SendMessage)
	_ = Conn.SetWriteDeadline(time.Time{})
	return err
}

type CoreClient struct {
	url      string
	conn     *websocket.Conn
	connMu   sync.RWMutex
	writeMu  sync.Mutex
	reconnMu sync.Mutex
	sendChan chan []byte
	closed   chan struct{}
	once     sync.Once
}

func NewCoreClient(coreURL string) *CoreClient {
	return &CoreClient{
		url:      coreURL,
		sendChan: make(chan []byte, coreSendQueueSize),
		closed:   make(chan struct{}),
	}
}

func (c *CoreClient) Connect() error {
	conn, err := ConnectCore(c.url)
	if err != nil {
		return err
	}
	c.setConn(conn)
	go c.keepAlive(conn)
	return nil
}

func (c *CoreClient) RunSendWorker() {
	for {
		select {
		case <-c.closed:
			return
		case message := <-c.sendChan:
			if err := c.sendNow(message); err != nil {
				log.Println("发送Core队列消息失败:", err.Error())
			}
		}
	}
}

func (c *CoreClient) Enqueue(message []byte) error {
	if len(message) == 0 {
		return errors.New("Core发送消息为空")
	}

	select {
	case <-c.closed:
		return errors.New("Core客户端已关闭")
	case c.sendChan <- message:
		return nil
	default:
		return errors.New("Core发送队列已满")
	}
}

func (c *CoreClient) sendNow(message []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	for {
		conn := c.currentConn()
		if conn == nil {
			if err := c.Reconnect(); err != nil {
				return err
			}
			continue
		}

		if err := SendWsMessage(message, conn); err != nil {
			log.Println("发送数据到Core失败，准备重连:", err.Error())
			if reconnErr := c.reconnect(conn); reconnErr != nil {
				return reconnErr
			}
			continue
		}
		return nil
	}
}

func (c *CoreClient) ReadMessage() ([]byte, error) {
	for {
		conn := c.currentConn()
		if conn == nil {
			if err := c.Reconnect(); err != nil {
				return nil, err
			}
			continue
		}

		_, payload, err := conn.ReadMessage()
		if err != nil {
			log.Println("读取Core消息失败，准备重连:", err.Error())
			if reconnErr := c.reconnect(conn); reconnErr != nil {
				return nil, reconnErr
			}
			continue
		}
		return payload, nil
	}
}

func (c *CoreClient) Reconnect() error {
	return c.reconnect(nil)
}

func (c *CoreClient) reconnect(failedConn *websocket.Conn) error {
	c.reconnMu.Lock()
	defer c.reconnMu.Unlock()

	if failedConn != nil {
		if !c.closeConnIfCurrent(failedConn) {
			return nil
		}
	} else {
		c.closeCurrentConn()
	}

	retryWait := coreMinRetryWait
	for {
		select {
		case <-c.closed:
			return errors.New("Core客户端已关闭")
		default:
		}

		log.Printf("Core连接断开，%s后尝试重连", retryWait)
		time.Sleep(retryWait)

		conn, err := ConnectCore(c.url)
		if err != nil {
			log.Println("Core重连失败:", err.Error())
			retryWait = nextRetryWait(retryWait)
			continue
		}

		c.setConn(conn)
		go c.keepAlive(conn)
		log.Println("Core重连成功")
		return nil
	}
}

func (c *CoreClient) WaitUntilConnected() {
	for {
		if err := c.Connect(); err != nil {
			log.Println("Core连接失败，进入重连等待:", err.Error())
			if err := c.Reconnect(); err != nil {
				log.Println(err.Error())
				return
			}
			return
		}

		log.Println("Core连接成功")
		return
	}
}

func (c *CoreClient) Close() error {
	c.once.Do(func() {
		close(c.closed)
	})

	c.connMu.Lock()
	defer c.connMu.Unlock()

	if c.conn == nil {
		return nil
	}
	err := c.conn.Close()
	c.conn = nil
	return err
}

func (c *CoreClient) currentConn() *websocket.Conn {
	c.connMu.RLock()
	defer c.connMu.RUnlock()
	return c.conn
}

func (c *CoreClient) setConn(conn *websocket.Conn) {
	c.connMu.Lock()
	defer c.connMu.Unlock()
	conn.SetReadLimit(10 * 1024 * 1024)
	_ = conn.SetReadDeadline(time.Now().Add(corePongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(corePongWait))
	})
	c.conn = conn
}

func (c *CoreClient) closeCurrentConn() {
	c.connMu.Lock()
	defer c.connMu.Unlock()

	if c.conn != nil {
		if err := c.conn.Close(); err != nil {
			log.Println("关闭Core连接失败:", err.Error())
		}
		c.conn = nil
	}
}

func (c *CoreClient) closeConnIfCurrent(conn *websocket.Conn) bool {
	c.connMu.Lock()
	defer c.connMu.Unlock()

	if c.conn != conn {
		return false
	}
	if err := c.conn.Close(); err != nil {
		log.Println("关闭Core连接失败:", err.Error())
	}
	c.conn = nil
	return true
}

func (c *CoreClient) keepAlive(conn *websocket.Conn) {
	ticker := time.NewTicker(corePingPeriod)
	defer ticker.Stop()

	for {
		select {
		case <-c.closed:
			return
		case <-ticker.C:
			if conn != c.currentConn() {
				return
			}

			c.writeMu.Lock()
			_ = conn.SetWriteDeadline(time.Now().Add(coreWriteWait))
			err := conn.WriteMessage(websocket.PingMessage, nil)
			_ = conn.SetWriteDeadline(time.Time{})
			c.writeMu.Unlock()

			if err != nil {
				log.Println("Core心跳发送失败，准备重连:", err.Error())
				if reconnErr := c.reconnect(conn); reconnErr != nil {
					log.Println(reconnErr.Error())
				}
				return
			}
		}
	}
}

func nextRetryWait(current time.Duration) time.Duration {
	current *= 2
	if current > coreMaxRetryWait {
		return coreMaxRetryWait
	}
	return current
}
