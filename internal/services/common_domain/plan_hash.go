package common_domain

import (
	"regexp"
	"strings"
)

var xmlQueryPlanHashRe = regexp.MustCompile(`(?i)QueryPlanHash="(0x[0-9A-Fa-f]+)"`)

// NormalizePlanHash canonicalizes a SQL Server query_plan_hash into "0x" + uppercase hex.
func NormalizePlanHash(h string) string {
	h = strings.TrimSpace(h)
	if len(h) >= 2 && (h[:2] == "0x" || h[:2] == "0X") {
		return "0x" + strings.ToUpper(h[2:])
	}
	return h
}

// ExtractPlanHashFromXML extracts and normalizes the first QueryPlanHash attribute from Showplan XML.
func ExtractPlanHashFromXML(xmlData string) string {
	if xmlData == "" {
		return ""
	}
	m := xmlQueryPlanHashRe.FindStringSubmatch(xmlData)
	if len(m) < 2 {
		return ""
	}
	return NormalizePlanHash(m[1])
}
