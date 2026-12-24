package triage

import (
	"regexp"
	"slices"
)

// Symptom은 환경 탓일 수 있는 실패의 겉모습이다. 오류 문구 대신 정해 둔 이름만 남긴다.
type Symptom string

// 증상 값.
const (
	DNS                Symptom = "dns"
	ConnectionRefused  Symptom = "connection_refused"
	ConnectionReset    Symptom = "connection_reset"
	ConnectTimeout     Symptom = "connect_timeout"
	NetworkUnreachable Symptom = "network_unreachable"
	ConnectionOther    Symptom = "connection_other"
	NavigationTimeout  Symptom = "navigation_timeout"
	LogUnreadable      Symptom = "log_unreadable"
)

// Symptoms는 한 실패에 여럿 맞을 때 앞의 것을 고르는 순서다. 원인에 가까운 것이 앞이다.
var Symptoms = []Symptom{
	DNS, ConnectionRefused, ConnectionReset, ConnectTimeout, NetworkUnreachable, ConnectionOther,
	NavigationTimeout, LogUnreadable,
}

var connectionSymptoms = map[Symptom]*regexp.Regexp{
	DNS:                regexp.MustCompile(`net::ERR_NAME_NOT_RESOLVED\b|\b(?:ENOTFOUND|EAI_AGAIN)\b`),
	ConnectionRefused:  regexp.MustCompile(`net::ERR_CONNECTION_REFUSED\b|\bECONNREFUSED\b`),
	ConnectionReset:    regexp.MustCompile(`net::ERR_(?:CONNECTION_(?:RESET|CLOSED|ABORTED)|EMPTY_RESPONSE)\b|\bECONNRESET\b`),
	ConnectTimeout:     regexp.MustCompile(`net::ERR_(?:CONNECTION_)?TIMED_OUT\b|\bETIMEDOUT\b`),
	NetworkUnreachable: regexp.MustCompile(`net::ERR_(?:ADDRESS_UNREACHABLE|NETWORK_CHANGED|INTERNET_DISCONNECTED)\b|\bEHOSTUNREACH\b`),
}

// symptom은 맞은 환경 규칙의 증상이다. 환경 규칙이 맞지 않았으면 ""다. 후보를 정하는 데는 쓰지 않는다.
func symptom(rules, errors []string) Symptom {
	if slices.Contains(rules, "connection") {
		for _, s := range Symptoms {
			if p := connectionSymptoms[s]; p != nil && slices.ContainsFunc(errors, p.MatchString) {
				return s
			}
		}
	}
	return ruleSymptom(rules)
}

// ruleSymptom은 규칙 이름만으로 정한 증상이다. symptom이 없는 앞 버전의 triage.json에도 쓴다.
func ruleSymptom(rules []string) Symptom {
	for _, r := range []struct {
		rule string
		s    Symptom
	}{{"connection", ConnectionOther}, {"navigation_timeout", NavigationTimeout}, {"log_unreadable", LogUnreadable}} {
		if slices.Contains(rules, r.rule) {
			return r.s
		}
	}
	return ""
}
