package dsl

import (
	"testing"
	"unicode/utf8"
)

func FuzzStreamingCommandParser(f *testing.F) {
	seeds := []struct {
		input string
		split int
	}{
		{"circle 320.5,180.25,42 #3566F0 id export_btn\n", 10},
		{"rect 10,20,300,400 #FFAA00 id r1\r\nlabel 50,60 #FFFFFF id lbl1 : Click here\n", 18},
		{"move 120,240 fast\nclick 120,240\ndrag 10,10 90,90\n", 12},
		{"polyline 1,2 3,4 5,6 #00FF88\narc 100,100,50,0,180 #3566F0\nplatter 10,10,200,80 : Step 1\nclear\n", 25},
		{"hotkey cmd+shift+space\ntext : hello world\npress enter\nrelease\nstop\n", 17},
		{"circle NaN,Inf,-5\nrect 1e9,2,3,4\n", 7},
		{"\xff\xfe\xfd\n", 2},
		{"", 0},
	}
	for _, s := range seeds {
		f.Add(s.input, s.split)
	}

	f.Fuzz(func(t *testing.T, input string, split int) {
		// Bound pathological fuzzer input length so each iteration stays sub-millisecond.
		if len(input) > 16384 {
			input = input[:16384]
		}

		// ModeTutorOnly MUST NEVER emit a write action command.
		tutorWhole := NewStreamingCommandParser(ModeTutorOnly)
		tutorCmds, tutorErr := tutorWhole.Feed(input)
		if tutorErr == nil {
			flushed, fErr := tutorWhole.Flush()
			if fErr == nil {
				tutorCmds = append(tutorCmds, flushed...)
			}
		}
		for _, c := range tutorCmds {
			if c.Kind == KindAction || c.Action != nil {
				t.Fatalf("ModeTutorOnly emitted forbidden write action: %+v", c)
			}
			if c.Kind == KindAnnotation && c.Annotation != nil {
				if _, err := ValidateAnnotation(*c.Annotation); err != nil {
					t.Fatalf("parser emitted annotation failing ValidateAnnotation: %v", err)
				}
			}
		}

		// ModeControlledExecution chunk-boundary invariance (whole vs 2-chunk split).
		execWhole := NewStreamingCommandParser(ModeControlledExecution)
		wholeCmds, wholeErr := execWhole.Feed(input)
		var wholeFlushErr error
		if wholeErr == nil {
			var flushed []Command
			flushed, wholeFlushErr = execWhole.Flush()
			wholeCmds = append(wholeCmds, flushed...)
		}
		wholeFailed := wholeErr != nil || wholeFlushErr != nil

		cut := 0
		if len(input) > 0 {
			if split < 0 {
				split = -split
			}
			cut = split % (len(input) + 1)
		}
		execSplit := NewStreamingCommandParser(ModeControlledExecution)
		part1, err1 := execSplit.Feed(input[:cut])
		var splitCmds []Command
		splitCmds = append(splitCmds, part1...)
		splitFailed := err1 != nil
		if !splitFailed {
			part2, err2 := execSplit.Feed(input[cut:])
			splitCmds = append(splitCmds, part2...)
			if err2 != nil {
				splitFailed = true
			} else {
				flushed, fErr := execSplit.Flush()
				splitCmds = append(splitCmds, flushed...)
				if fErr != nil {
					splitFailed = true
				}
			}
		}

		if utf8.ValidString(input) && wholeFailed != splitFailed {
			t.Fatalf("chunk-boundary mismatch at cut=%d: wholeFailed=%v splitFailed=%v", cut, wholeFailed, splitFailed)
		}
		if !wholeFailed && !splitFailed && len(wholeCmds) != len(splitCmds) {
			t.Fatalf("chunk-boundary command count mismatch: whole=%d split=%d", len(wholeCmds), len(splitCmds))
		}
	})
}

func BenchmarkParseLines(b *testing.B) {
	payload := "rect 120,220,480,320 #3566F0 id box1\n" +
		"circle 360,270,28 #22C55E id dot1\n" +
		"label 140,190 #FFFFFF id lbl1 : Verify button\n" +
		"line 120,220 360,270 #F59E0B\n" +
		"clear\n"
	p := NewStreamingCommandParser(ModeTutorOnly)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p.Reset()
		cmds, err := p.Feed(payload)
		if err != nil || len(cmds) != 5 {
			b.Fatalf("unexpected parse outcome: cmds=%d err=%v", len(cmds), err)
		}
	}
}
