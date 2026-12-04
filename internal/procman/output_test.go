package procman

import (
	"bytes"
	"testing"
)

func TestReplayAfterBudgetAndPolicyTruncation(t *testing.T) {
	b := output{window: 8}
	b.append(0, []byte("abcdef"))
	b.append(1, []byte("ghijk"))
	b.discard()
	b.append(2, []byte("lm"))
	page := b.page(Info{}, 1)
	if !page.Truncated || page.Earliest != 11 || page.Next != 13 || page.End != 13 || len(page.Frames) != 1 || page.Frames[0].Channel != "pty" || string(page.Frames[0].Data) != "lm" {
		t.Fatal(page)
	}
	capped := output{window: 64, limit: 4}
	capped.append(0, []byte("abc"))
	capped.append(1, []byte("def"))
	capped.append(0, []byte("ghi"))
	page = capped.page(Info{}, 3)
	if !page.Truncated || page.End != 4 || len(page.Frames) != 1 || string(page.Frames[0].Data) != "d" {
		t.Fatal(page)
	}
	large := output{window: 2 * MaxRead}
	large.append(0, bytes.Repeat([]byte("x"), 2*MaxRead))
	page = large.page(Info{}, 0)
	if page.Next != MaxRead || page.End != 2*MaxRead {
		t.Fatal(page.Next, page.End)
	}
}
