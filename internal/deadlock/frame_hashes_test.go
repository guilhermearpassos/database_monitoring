package deadlock

import "testing"

func TestNormalizeSQLHandleHex(t *testing.T) {
	if _, _, ok := NormalizeSQLHandleHex("0x0000000000000000"); ok {
		t.Fatalf("expected all-zero sqlhandle to be rejected")
	}
	if _, _, ok := NormalizeSQLHandleHex(""); ok {
		t.Fatalf("expected empty sqlhandle to be rejected")
	}
	norm, raw, ok := NormalizeSQLHandleHex(" 0X02000000AB ")
	if !ok || norm != "0x02000000ab" || len(raw) != 5 {
		t.Fatalf("unexpected normalize result: norm=%q len=%d ok=%v", norm, len(raw), ok)
	}
}

func TestParseXMLAndApplyQueryHashes(t *testing.T) {
	xmlStr := `<deadlock>
		<victim-list><victimProcess id="p1" /></victim-list>
		<process-list>
			<process id="p1" spid="55" waittime="100" currentdbname="OrdersDB">
				<executionStack>
					<frame procname="adhoc" line="2" stmtstart="112" stmtend="400" sqlhandle="0x02000000AABBCC">UPDATE Orders SET x=1</frame>
				</executionStack>
			</process>
			<process id="p2" spid="56" waittime="50" currentdbname="OrdersDB">
				<executionStack>
					<frame procname="adhoc" line="1" stmtstart="2" stmtend="200" sqlhandle="0x02000000DDEEFF">UPDATE Accounts SET y=2</frame>
				</executionStack>
			</process>
		</process-list>
		<resource-list />
	</deadlock>`

	parsed, err := ParseXML(xmlStr)
	if err != nil {
		t.Fatalf("ParseXML: %v", err)
	}
	if parsed.Processes[0].Frames[0].StmtStart != 112 || parsed.Processes[0].Frames[0].StmtEnd != 400 {
		t.Fatalf("expected stmtstart=112 stmtend=400, got %+v", parsed.Processes[0].Frames[0])
	}

	hashes := ApplyQueryHashes(parsed, map[string]string{
		"0x02000000aabbcc:112": "hashA=",
		"0x02000000ddeeff":     "hashB=",
	})
	if len(hashes) != 2 || hashes[0] != "hashA=" || hashes[1] != "hashB=" {
		t.Fatalf("unexpected resolved hashes: %v", hashes)
	}
	if parsed.Processes[0].QueryHash != "hashA=" || parsed.Processes[0].Frames[0].QueryHash != "hashA=" {
		t.Fatalf("process 0 query_hash not populated: %+v", parsed.Processes[0])
	}
	if parsed.Processes[1].QueryHash != "hashB=" || parsed.Processes[1].Frames[0].QueryHash != "hashB=" {
		t.Fatalf("process 1 fallback query_hash not populated: %+v", parsed.Processes[1])
	}
	victims := VictimQueryHashes(parsed)
	if len(victims) != 1 || victims[0] != "hashA=" {
		t.Fatalf("expected victim query hashes [hashA=], got %v", victims)
	}
}
