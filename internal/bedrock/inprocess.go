package bedrock

import (
	"encoding/json"
	"os"
	"sync"
)

// Call is one control request, in the private endpoint's JSON, and where its answer goes (buffered: the event loop
// never waits for the caller).
type Call struct {
	Request []byte
	Reply   chan<- Reply
}

// Reply is the endpoint's answer: the result's JSON, or the error the endpoint would have sent.
type Reply struct {
	Result []byte
	Error  string
	Failed bool
}

var fit = sync.OnceValue(func() error {
	if config := os.Getenv("AZALEAJS_BEDROCK_FIT"); config != "" {
		return loadTuning(config)
	}
	return nil
})

// Play runs one headless player in process, as the endpoint would, taking its requests from calls. It returns when
// calls closes, a quit is answered or the connection fails. assets names a copy of the vanilla resource pack, or is empty.
func Play(addr, name, assets string, calls <-chan Call) error {
	if err := fit(); err != nil {
		return err
	}
	vanilla, err := openVanilla(assets)
	if err != nil {
		return err
	}
	requests := make(chan request)
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer close(requests)
		for {
			var call Call
			var ok bool
			select {
			case call, ok = <-calls:
				if !ok {
					return
				}
			case <-done:
				return
			}
			var r request
			if err := json.Unmarshal(call.Request, &r); err != nil {
				call.Reply <- Reply{Error: err.Error(), Failed: true}
				continue
			}
			r.reply = call.Reply
			select {
			case requests <- r:
			case <-done:
				return
			}
		}
	}()
	return play(addr, name, vanilla, requests, func(r request, result any, err error) error {
		if err != nil {
			r.reply <- Reply{Error: err.Error(), Failed: true}
			return nil
		}
		data, err := encode(result)
		if err != nil {
			r.reply <- Reply{Error: err.Error(), Failed: true}
			return nil
		}
		r.reply <- Reply{Result: data}
		return nil
	})
}
