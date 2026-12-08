package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/evolution-foundation/evolution-go/pkg/call/gateway"
)

type portal struct {
	base   *url.URL
	key    string
	client *http.Client
}

func (p *portal) post(ctx context.Context, action, cookie string, body, result any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base.JoinPath("/internal/voip", action).String(), bytes.NewReader(data))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("X-Call-Gateway-Key", p.key)
	if cookie != "" {
		request.Header.Set("Cookie", cookie)
	}
	response, err := p.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("portal %s returned HTTP %d", action, response.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(response.Body, 8192)).Decode(result)
}

func (p *portal) authorize(request *http.Request, instanceID string) (string, error) {
	cookie := request.Header.Get("Cookie")
	if cookie == "" {
		return "", errors.New("portal session required")
	}
	var session struct {
		OperatorID string `json:"operatorId"`
	}
	err := p.post(request.Context(), "authorize", cookie, map[string]string{"instanceId": instanceID}, &session)
	return session.OperatorID, err
}

func (p *portal) assign(ctx context.Context, state gateway.State) (gateway.Assignment, error) {
	var target gateway.Assignment
	request := map[string]string{"instanceId": state.InstanceID, "callId": state.CallID, "number": state.Number, "peer": state.Peer}
	err := p.post(ctx, "assign", "", request, &target)
	return target, err
}

func (p *portal) authorizeDial(ctx context.Context, request gateway.DialRequest) (gateway.Contact, error) {
	var contact gateway.Contact
	err := p.post(ctx, "authorize-dial", "", request, &contact)
	return contact, err
}

func run(ctx context.Context) error {
	base, err := url.Parse(os.Getenv("EVOGO_CALL_APP_URL"))
	key := os.Getenv("EVOGO_CALL_GATEWAY_KEY")
	if err != nil || base.Host == "" || (base.Scheme != "https" && base.Scheme != "http") || base.User != nil || base.RawQuery != "" || base.Fragment != "" || key == "" {
		return errors.New("set EVOGO_CALL_APP_URL and EVOGO_CALL_GATEWAY_KEY")
	}
	file := os.Getenv("EVOGO_CALL_INSTANCES_FILE")
	if file == "" {
		return errors.New("set EVOGO_CALL_INSTANCES_FILE to the protected JSON configuration")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	instances := make(map[string]gateway.Instance)
	if err := json.Unmarshal(data, &instances); err != nil {
		return errors.New("invalid Evolution GO instances JSON")
	}
	p := &portal{base: base, key: key, client: &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	calls, err := gateway.New(gateway.Config{
		Instances: instances, Authorize: p.authorize, Assign: p.assign, AuthorizeDial: p.authorizeDial,
	})
	if err != nil {
		return err
	}
	address := os.Getenv("EVOGO_CALL_GATEWAY_ADDR")
	if address == "" {
		address = "127.0.0.1:8091"
	}
	mux := http.NewServeMux()
	mux.Handle("GET /voip/socket", calls)
	server := &http.Server{Addr: address, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go calls.Run(ctx)
	stop := context.AfterFunc(ctx, func() { _ = server.Close() })
	defer stop()
	log.Printf("Call gateway listening on %s", address)
	err = server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}
