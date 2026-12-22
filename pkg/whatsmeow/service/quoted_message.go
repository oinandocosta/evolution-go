package whatsmeow_service

import "go.mau.fi/whatsmeow/proto/waE2E"

func annotateQuotedMessage(dataMap map[string]interface{}, message *waE2E.Message) {
	contextInfo := getContextInfoFromMessage(message)
	if contextInfo.GetStanzaID() == "" {
		return
	}
	quoted := map[string]interface{}{
		"stanzaID":    contextInfo.GetStanzaID(),
		"participant": contextInfo.GetParticipant(),
	}
	if quotedMessage := contextInfo.GetQuotedMessage(); quotedMessage != nil {
		quoted["quotedMessage"] = quotedMessage
	}
	dataMap["quoted"] = quoted
	dataMap["isQuoted"] = true
}
