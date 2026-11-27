package main

import (
	"bufio"
	"os"
	"testing"
)

// With PARITY=out.jsonl, writes what the app keeps of each test record, so a
// script can compare it with the site's own check in worker/collect.js.
func TestParityOutput(t *testing.T) {
	out := os.Getenv("PARITY")
	if out == "" {
		t.Skip("set PARITY=<file> to write the comparison file")
	}
	in, err := os.Open("testdata/parity_inputs.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		r := checkRecord(sc.Bytes())
		if r.OK {
			f.Write(r.JSON)
		} else {
			f.WriteString("null")
		}
		f.WriteString("\n")
	}
}
