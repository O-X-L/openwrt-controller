package mqttservice

type fakeBroker struct {
	PublishFunc   func(topic string, payload []byte) error
	SubscribeErr  error
	published     []publishedMsg
	subscriptions map[string]func(topic string, payload []byte)
	// connected backs IsDeviceConnected. A nil map (the zero value) reports
	// every device connected - the harmless/happy-path default every other
	// test double in this codebase also defaults to. Once a test sets this
	// to a non-nil map, it becomes an explicit allowlist: any connectID not
	// a true-valued key in it reports disconnected - not "connected unless
	// explicitly marked false".
	connected map[string]bool
}

type publishedMsg struct {
	Topic   string
	Payload []byte
}

func (f *fakeBroker) Subscribe(topic string, handler func(topic string, payload []byte)) error {
	if f.SubscribeErr != nil {
		return f.SubscribeErr
	}
	if f.subscriptions == nil {
		f.subscriptions = map[string]func(topic string, payload []byte){}
	}
	f.subscriptions[topic] = handler
	return nil
}

func (f *fakeBroker) Publish(topic string, payload []byte) error {
	f.published = append(f.published, publishedMsg{Topic: topic, Payload: payload})
	if f.PublishFunc != nil {
		return f.PublishFunc(topic, payload)
	}
	return nil
}

func (f *fakeBroker) Disconnect() {}

func (f *fakeBroker) IsDeviceConnected(connectID string) bool {
	if f.connected == nil {
		return true
	}
	return f.connected[connectID]
}
