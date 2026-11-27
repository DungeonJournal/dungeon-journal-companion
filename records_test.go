package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestHisRealSavedFile(t *testing.T) {
	data, err := os.ReadFile("testdata/real_brd.lua")
	if err != nil {
		t.Fatal(err)
	}
	recs, err := parseRecords(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || !recs[0].OK || recs[0].S != 1 {
		t.Fatalf("got %+v", recs)
	}
	var r map[string]any
	_ = json.Unmarshal(recs[0].JSON, &r)
	if r["g"] != "Creature-0-50075-230-11485021-8911-E7798D9D9C" || r["n"].(float64) != 8911 || r["m"].(float64) != 230 {
		t.Fatalf("bad record %s", recs[0].JSON)
	}
	if _, has := r["s"]; has {
		t.Fatalf("s should not be sent: %s", recs[0].JSON)
	}
}

func TestWowStyleFile(t *testing.T) {
	file := `
ForeverDungeonJournalCollect = {
	["records"] = {
		"{\"k\":\"unit\",\"n\":9019,\"lv\":-1,\"r\":\"worldboss\",\"m\":230,\"nm\":\"Emperor \\\"Dagran\\\" Thaurissan\",\"t\":1795789542,\"s\":1}", -- [1]
		"{\"k\":\"loot\",\"g\":\"GameObject-0-50075-230-11485021-160845-0000ABCDEF\",\"n\":160845,\"o\":1,\"m\":230,\"i\":[[1,2]],\"t\":1795789542,\"s\":2}", -- [2]
		[4] = "{\"k\":\"kill\",\"g\":\"Creature-0-1-230-1-9019-0000000001\",\"n\":9019,\"m\":230,\"boss\":1,\"t\":1795789542,\"s\":4}",
		"{\"k\":\"loot\",\"g\":\"Creature-0-1-230-1-9019-0000000002\",\"n\":9018,\"m\":230,\"t\":1795789542,\"s\":5}", -- wrong npc
		"{\"k\":\"qa\",\"q\":4134,\"ti\":\"Lost Thunderbrew Recipe\",\"ob\":[\"Thunderbrew Lager 0/1\"],\"r\":[[11964,1]],\"zz\":9,\"t\":1795789542,\"s\":6}",
		"not json", -- [7]
	},
	["pending"] = {
	},
	["seq"] = 6,
}
`
	recs, err := parseRecords([]byte(file))
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 6 {
		t.Fatalf("want 6 records, got %d", len(recs))
	}
	ok := []bool{true, true, true, false, true, false}
	for i, r := range recs {
		if r.OK != ok[i] {
			t.Errorf("record %d: OK=%v want %v (%s)", i, r.OK, ok[i], r.JSON)
		}
	}
	if !strings.Contains(string(recs[0].JSON), `Emperor \"Dagran\" Thaurissan`) {
		t.Errorf("escaped name lost: %s", recs[0].JSON)
	}
	if strings.Contains(string(recs[4].JSON), "zz") {
		t.Errorf("unknown field kept: %s", recs[4].JSON)
	}
	if recs[2].S != 4 {
		t.Errorf("s of record 3 = %d", recs[2].S)
	}
}

func TestUnfinishedFile(t *testing.T) {
	if _, err := parseRecords([]byte(`ForeverDungeonJournalCollect = { ["records"] = { "{}", `)); err == nil {
		t.Fatal("a half-written file should be an error")
	}
	recs, err := parseRecords([]byte(`SomethingElse = {}`))
	if err != nil || recs != nil {
		t.Fatal("a file without the addon's data is just empty")
	}
}
