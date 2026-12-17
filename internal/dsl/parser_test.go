package dsl

import (
	"errors"
	"strings"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestStreamingParserChunkedAnnotationsArcAndCRLF(t *testing.T) {
	// Same stream split at arbitrary 1-byte and multi-byte boundaries (including CRLF & CJK UTF-8).
	script := "circle 320.5,180.25,42 #3566F0 id export_btn\r\narc 100,100,40,0,180 #FF00AA id arc1\r\nlabel 320.5,120 blue id export_tip : 点击这里导出\r\nline 10,10 20,20 red\r\nclear\r\n"

	for _, step := range []int{1, 2, 3, 7, 19, len(script)} {
		p := NewStreamingCommandParser(ModeTutorOnly)
		var all []Command
		for i := 0; i < len(script); i += step {
			end := i + step
			if end > len(script) {
				end = len(script)
			}
			cmds, err := p.Feed(script[i:end])
			if err != nil {
				t.Fatalf("step=%d feed err: %v", step, err)
			}
			all = append(all, cmds...)
		}
		tail, err := p.Flush()
		if err != nil {
			t.Fatalf("step=%d flush err: %v", step, err)
		}
		all = append(all, tail...)
		if len(all) != 5 {
			t.Fatalf("step=%d expected 5 commands, got %d", step, len(all))
		}
		if all[1].Annotation.Op != AnnotArc || all[1].Annotation.EndAngle != 180 {
			t.Fatalf("unexpected arc: %+v", all[1].Annotation)
		}
		if all[2].Annotation.Text != "点击这里导出" {
			t.Fatalf("UTF-8 chunking corrupted text: %q", all[2].Annotation.Text)
		}
	}
}

func TestStreamingParserRejectsNonFiniteNumbersAndUnknownModes(t *testing.T) {
	cases := []string{
		"circle NaN,1,10\n",
		"circle 1,2,NaN\n",
		"circle 1,2,+Inf\n",
		"rect 0,0,+Inf,1\n",
		"arc 1,2,3,NaN,90\n",
		"move NaN,1\n",
		"click 1,-Inf\n",
		"scroll Infinity\n",
		"circle 1,2,3 #ZZZZZZ\n",
		"circle 1,2,3 red blue\n",
		"circle 1,2,3 id a id b\n",
		"line 0,0 1,1 2,2\n",
	}
	for _, input := range cases {
		p := NewStreamingCommandParser(ModeControlledExecution)
		cmds, err := p.Feed(input)
		if err == nil || len(cmds) != 0 {
			t.Errorf("expected rejection for %q, got cmds=%v err=%v", input, cmds, err)
		}
	}

	// Unknown ParseMode MUST NOT allow write actions.
	pUnknown := NewStreamingCommandParser(ParseMode(99))
	if _, err := pUnknown.Feed("click 10,20\n"); !errors.Is(err, ErrActionDisallowedInTutorMode) {
		t.Fatalf("unknown ParseMode must reject write actions, got %v", err)
	}
}

func TestStreamingParserOverlongLineLatchesErrorAndRejectsBareCRAndInvalidUTF8(t *testing.T) {
	p := NewStreamingCommandParser(ModeControlledExecution)
	overlong := strings.Repeat("a", 4097)
	if _, err := p.Feed(overlong); err == nil {
		t.Fatal("expected overlong line error")
	}
	// Subsequent chunk carrying injected command tail MUST NOT be parsed until Reset().
	if cmds, err := p.Feed("click 10,10\n"); err == nil || len(cmds) != 0 {
		t.Fatalf("parser must latch error after overlong line, got cmds=%v err=%v", cmds, err)
	}
	if cmds, err := p.Flush(); err == nil || len(cmds) != 0 {
		t.Fatalf("Flush must remain latched in error until Reset, got cmds=%v err=%v", cmds, err)
	}

	p.Reset()
	cmds, err := p.Feed("move 400,300 deliberate\n")
	if err != nil || len(cmds) != 1 || cmds[0].Action.Speed != domain.SpeedDeliberate {
		t.Fatalf("expected clean parse after Reset, got cmds=%v err=%v", cmds, err)
	}

	// Bare CR must fail.
	pCR := NewStreamingCommandParser(ModeTutorOnly)
	if _, err := pCR.Feed("clear\rclear\n"); err == nil {
		t.Fatal("expected bare CR to be rejected")
	}

	// Invalid UTF-8 must fail.
	pUTF8 := NewStreamingCommandParser(ModeTutorOnly)
	if _, err := pUTF8.Feed("label 10,10 : \xff\xfe\n"); err == nil {
		t.Fatal("expected invalid UTF-8 to be rejected")
	}
}
