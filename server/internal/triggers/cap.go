package triggers

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"strings"
)

// CAPAlert models an OASIS Common Alerting Protocol (CAP 1.2) alert.
type CAPAlert struct {
	Identifier  string `json:"identifier"`
	Sender      string `json:"sender"`
	Sent        string `json:"sent"`
	Status      string `json:"status"`   // Actual, Exercise, System, Test, Draft
	MsgType     string `json:"msg_type"` // Alert, Update, Cancel, Ack, Error
	Scope       string `json:"scope"`
	Severity    string `json:"severity"` // Extreme, Severe, Moderate, Minor, Unknown
	Urgency     string `json:"urgency"`  // Immediate, Expected, Future, Past, Unknown
	Certainty   string `json:"certainty"`
	Headline    string `json:"headline"`
	Description string `json:"description"`
	Instruction string `json:"instruction"`
}

// IsEmergency reports whether the CAP alert warrants Priority 1 emergency preemption.
func (c *CAPAlert) IsEmergency() bool {
	if c == nil {
		return false
	}
	if strings.EqualFold(c.MsgType, "Cancel") {
		return false
	}
	if strings.EqualFold(c.Status, "Exercise") || strings.EqualFold(c.Status, "Draft") {
		return false
	}
	return strings.EqualFold(c.Severity, "Extreme") ||
		strings.EqualFold(c.Severity, "Severe") ||
		strings.EqualFold(c.Urgency, "Immediate")
}

type capXMLAlert struct {
	XMLName    xml.Name    `xml:"alert"`
	Identifier string      `xml:"identifier"`
	Sender     string      `xml:"sender"`
	Sent       string      `xml:"sent"`
	Status     string      `xml:"status"`
	MsgType    string      `xml:"msgType"`
	Scope      string      `xml:"scope"`
	Info       []capXMLInfo `xml:"info"`
}

type capXMLInfo struct {
	Language    string `xml:"language"`
	Event       string `xml:"event"`
	Urgency     string `xml:"urgency"`
	Severity    string `xml:"severity"`
	Certainty   string `xml:"certainty"`
	Headline    string `xml:"headline"`
	Description string `xml:"description"`
	Instruction string `xml:"instruction"`
}

// ParseCAP decodes an OASIS CAP 1.2 XML or JSON alert document.
func ParseCAP(raw []byte) (*CAPAlert, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("empty CAP payload")
	}

	if trimmed[0] == '{' {
		var out CAPAlert
		if err := json.Unmarshal(trimmed, &out); err != nil {
			return nil, err
		}
		if out.Identifier == "" || out.Headline == "" {
			return nil, errors.New("CAP JSON requires identifier and headline")
		}
		if out.Status == "" {
			out.Status = "Actual"
		}
		if out.MsgType == "" {
			out.MsgType = "Alert"
		}
		return &out, nil
	}

	var doc capXMLAlert
	if err := xml.Unmarshal(trimmed, &doc); err != nil {
		return nil, err
	}
	if doc.Identifier == "" {
		return nil, errors.New("CAP XML missing <identifier>")
	}
	out := &CAPAlert{
		Identifier: doc.Identifier,
		Sender:     doc.Sender,
		Sent:       doc.Sent,
		Status:     defaultStr(doc.Status, "Actual"),
		MsgType:    defaultStr(doc.MsgType, "Alert"),
		Scope:      defaultStr(doc.Scope, "Public"),
	}
	if len(doc.Info) > 0 {
		info := doc.Info[0]
		out.Urgency = info.Urgency
		out.Severity = info.Severity
		out.Certainty = info.Certainty
		out.Headline = defaultStr(info.Headline, info.Event)
		out.Description = info.Description
		out.Instruction = info.Instruction
	}
	return out, nil
}

func defaultStr(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return strings.TrimSpace(v)
}
