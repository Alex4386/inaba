package threadlog

import (
	"strconv"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// IsWork says an item is one of a turn's steps. A workflow's agents stay in view, as they go on
// after the turn that started them.
func IsWork(it *inabav1.ThreadLogItem) bool {
	switch k := it.Kind.(type) {
	case *inabav1.ThreadLogItem_Thought, *inabav1.ThreadLogItem_Raw_:
		return true
	case *inabav1.ThreadLogItem_Tool_:
		return len(k.Tool.Agents) == 0
	}
	return false
}

// compacting is a compaction under way: said over the message box, beside the background work, not in the log,
// until it ends, where it took place.
func compacting(it *inabav1.ThreadLogItem) bool {
	return it.GetCompaction().GetStatus() == "in_progress"
}

// answeredAsk is a question to the person, a form or a permission, that was answered: it is one of the turn's
// steps, in its place among them. Left in view, it was drawn under all of them, below the work it came before.
func answeredAsk(it *inabav1.ThreadLogItem) bool {
	return it.GetForm().GetAnswer() != "" || it.GetPermission().GetAnswer() != ""
}

// Blocks lays a log out for reading, keyed. Within each turn, the steps the agent took (thinking,
// tool calls, questions it asked that were answered, compactions, and what it said along the way) become
// one foldable block, and the turn's last message stands on its own as the answer. A question still
// waiting, errors and notes always stay in view. A compaction left in view was drawn under all the steps,
// below the work it came before; one that is all a turn did (/compact) stays in view. One under way is not laid
// out (compacting).
func Blocks(items []*inabav1.ThreadLogItem) []*inabav1.ThreadLogBlock {
	var out []*inabav1.ThreadLogBlock
	single := func(i int) {
		out = append(out, &inabav1.ThreadLogBlock{Kind: &inabav1.ThreadLogBlock_Item{Item: uint32(i)}})
	}
	for i := 0; i < len(items); {
		turn := items[i].GetTurn()
		if turn == nil {
			if !compacting(items[i]) {
				single(i)
			}
			i++
			continue
		}
		end := i + 1
		for end < len(items) && items[end].GetTurn() == nil && items[end].GetUser() == nil {
			end++
		}
		answer := -1
		if turn.EndedAt != nil {
			for j := end - 1; j > i; j-- {
				if items[j].GetAssistant() != nil {
					answer = j
					break
				}
			}
		}
		var folded []uint32
		hasWork := false
		for j := i + 1; j < end; j++ {
			if j != answer && (IsWork(items[j]) || answeredAsk(items[j]) || items[j].GetAssistant() != nil || items[j].GetCompaction() != nil && !compacting(items[j])) {
				folded = append(folded, uint32(j))
				hasWork = hasWork || IsWork(items[j]) || answeredAsk(items[j])
			}
		}
		if hasWork || turn.EndedAt == nil {
			out = append(out, &inabav1.ThreadLogBlock{Kind: &inabav1.ThreadLogBlock_Work_{Work: &inabav1.ThreadLogBlock_Work{Turn: uint32(i), Items: folded}}})
		} else {
			folded = nil
		}
		// What is not folded stays in its original order.
		f := 0
		for j := i + 1; j < end; j++ {
			if f < len(folded) && folded[f] == uint32(j) {
				f++
				continue
			}
			if !compacting(items[j]) {
				single(j)
			}
		}
		i = end
	}
	keyed(items, out)
	return out
}

// keyed gives the blocks keys that stay with them as older turns are read in above, so one does not
// take over another's state (a step log left open). One without a mark of its own is keyed after
// the last block before it that has one.
func keyed(items []*inabav1.ThreadLogItem, blocks []*inabav1.ThreadLogBlock) {
	mark, n := "top", 0
	used := map[string]bool{}
	for _, b := range blocks {
		own := ""
		if w := b.GetWork(); w != nil {
			own = "s" + strconv.FormatUint(items[w.Turn].GetTurn().Seq, 10)
		} else {
			switch k := items[b.GetItem()].Kind.(type) {
			case *inabav1.ThreadLogItem_User_:
				own = "s" + strconv.FormatUint(k.User.Seq, 10)
			case *inabav1.ThreadLogItem_Assistant:
				own = "s" + strconv.FormatUint(k.Assistant.Seq, 10)
			case *inabav1.ThreadLogItem_Tool_:
				own = "t" + k.Tool.Id
			case *inabav1.ThreadLogItem_Permission_:
				own = "p" + k.Permission.RequestId
			case *inabav1.ThreadLogItem_Form_:
				own = "p" + k.Form.RequestId
			}
		}
		// A provider reusing an id is no reason to break the list.
		if own != "" && !used[own] {
			used[own] = true
			mark, n = own, 0
			b.Key = own
			continue
		}
		n++
		b.Key = mark + "+" + strconv.Itoa(n)
	}
}
