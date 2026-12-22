package send_handler

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	instance_model "github.com/evolution-foundation/evolution-go/pkg/instance/model"
	auth_middleware "github.com/evolution-foundation/evolution-go/pkg/middleware"
	send_service "github.com/evolution-foundation/evolution-go/pkg/sendMessage/service"
	"github.com/gin-gonic/gin"
)

type quoteRecordingSendService struct {
	send_service.SendService
	quoted send_service.QuotedStruct
	called bool
}

func (s *quoteRecordingSendService) SendText(data *send_service.TextStruct, _ *instance_model.Instance) (*send_service.MessageSendStruct, error) {
	s.quoted, s.called = data.Quoted, true
	return &send_service.MessageSendStruct{}, nil
}

func (s *quoteRecordingSendService) SendMediaUrl(data *send_service.MediaStruct, _ *instance_model.Instance) (*send_service.MessageSendStruct, error) {
	s.quoted, s.called = data.Quoted, true
	return &send_service.MessageSendStruct{}, nil
}

func (s *quoteRecordingSendService) SendMediaFile(data *send_service.MediaStruct, _ []byte, _ *instance_model.Instance) (*send_service.MessageSendStruct, error) {
	s.quoted, s.called = data.Quoted, true
	return &send_service.MessageSendStruct{}, nil
}

func newQuoteHandlerRouter(s *quoteRecordingSendService) *gin.Engine {
	router := gin.New()
	router.Use(func(ctx *gin.Context) {
		ctx.Set("instance", &instance_model.Instance{})
		ctx.Next()
	})
	handler := NewSendHandler(s)
	jidValidation := auth_middleware.NewJIDValidationMiddleware().ValidateNumberFieldWithFormatJid()
	router.POST("/send/text", jidValidation, handler.SendText)
	router.POST("/send/media", jidValidation, handler.SendMedia)
	return router
}

func TestQuotedPreviewJSONRequests(t *testing.T) {
	for _, test := range []struct {
		name, path, body string
		status           int
		wantLegacy       bool
	}{
		{"text", "/send/text", `{"number":"1234@lid","text":"Reply","quoted":{"messageId":"original","participant":"1234@lid","quotedMessage":{"conversation":"Original"}}}`, http.StatusOK, false},
		{"media URL", "/send/media", `{"number":"1234@lid","type":"video","url":"https://example.test/video.mp4","quoted":{"messageId":"original","participant":"1234@lid","quotedMessage":{"conversation":"Original"}}}`, http.StatusOK, false},
		{"media base64", "/send/media", `{"number":"1234@lid","type":"document","url":"AAE=","quoted":{"messageId":"original","participant":"1234@lid","quotedMessage":{"conversation":"Original"}}}`, http.StatusOK, false},
		{"legacy", "/send/text", `{"number":"1234@lid","text":"Reply","quoted":{"messageId":"original","participant":"1234@lid"}}`, http.StatusOK, true},
		{"reject raw media", "/send/text", `{"number":"1234@lid","text":"Reply","quoted":{"messageId":"original","participant":"1234@lid","quotedMessage":{"imageMessage":{"mediaKey":"AAAA"}}}}`, http.StatusBadRequest, false},
		{"reject incomplete", "/send/media", `{"number":"1234@lid","type":"video","url":"https://example.test/video.mp4","quoted":{"messageId":"original","quotedMessage":{"conversation":"Original"}}}`, http.StatusBadRequest, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			stub := &quoteRecordingSendService{}
			router := newQuoteHandlerRouter(stub)
			request := httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(test.body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != test.status || stub.called != (test.status == http.StatusOK) {
				t.Fatalf("unexpected response: %d %s", response.Code, response.Body)
			}
			if !stub.called {
				return
			}
			if stub.quoted.MessageID != "original" || stub.quoted.Participant != "1234@lid" {
				t.Fatalf("reply reference lost: %#v", stub.quoted)
			}
			if test.wantLegacy {
				if stub.quoted.QuotedMessage != nil {
					t.Fatal("legacy request acquired a preview")
				}
			} else if stub.quoted.QuotedMessage == nil || stub.quoted.QuotedMessage.Conversation == nil || *stub.quoted.QuotedMessage.Conversation != "Original" {
				t.Fatal("preview not passed to send service")
			}
		})
	}
}

func TestQuotedPreviewMultipart(t *testing.T) {
	for _, test := range []struct {
		name, preview string
		status        int
	}{
		{"valid", `{"documentMessage":{"fileName":"original.pdf","caption":"Original"}}`, http.StatusOK},
		{"legacy", "", http.StatusOK},
		{"invalid JSON", `{broken`, http.StatusBadRequest},
		{"unsafe field", `{"documentMessage":{"fileName":"original.pdf","mediaKey":"AAAA"}}`, http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			for key, value := range map[string]string{
				"number": "1234@lid", "type": "document", "quoted.messageId": "original", "quoted.participant": "1234@lid", "quoted.quotedMessage": test.preview,
			} {
				if err := writer.WriteField(key, value); err != nil {
					t.Fatal(err)
				}
			}
			file, err := writer.CreateFormFile("file", "reply.pdf")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := file.Write([]byte("test file")); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			stub := &quoteRecordingSendService{}
			request := httptest.NewRequest(http.MethodPost, "/send/media", &body)
			request.Header.Set("Content-Type", writer.FormDataContentType())
			response := httptest.NewRecorder()
			newQuoteHandlerRouter(stub).ServeHTTP(response, request)
			if response.Code != test.status || stub.called != (test.status == http.StatusOK) {
				t.Fatalf("unexpected response: %d %s", response.Code, response.Body)
			}
			if stub.called && test.preview != "" {
				if stub.quoted.QuotedMessage == nil || stub.quoted.QuotedMessage.DocumentMessage == nil || *stub.quoted.QuotedMessage.DocumentMessage.FileName != "original.pdf" {
					t.Fatalf("multipart preview lost: %#v", stub.quoted)
				}
			}
		})
	}
}
