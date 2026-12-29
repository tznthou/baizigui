package server

import (
	"sync"

	"baizigui/internal/kind"
	"baizigui/internal/mover"
	"baizigui/internal/plan"
)

// flow 記下這件工作裡每個檔案去了哪一格，畫面照著播放。
// 只記真的發生過的事，所以看到的動畫就是實際進度。
type flow struct {
	mu     sync.Mutex
	kinds  map[string]int // 一開始散落的檔案，依種類計數
	events []flowEvent
}

type flowEvent struct {
	Kind   string `json:"k"`
	Name   string `json:"n"`
	Drawer string `json:"d"` // 空字串表示留在原地
}

// pile 記下一開始有哪些檔案。
func (f *flow) pile(kinds map[string]int) {
	f.mu.Lock()
	f.kinds = kinds
	f.mu.Unlock()
}

func (f *flow) pileItems(items []*plan.Item) {
	m := map[string]int{}
	for _, it := range items {
		m[it.Kind]++
	}
	f.pile(m)
}

func (f *flow) add(k, name, drawer string) {
	f.mu.Lock()
	f.events = append(f.events, flowEvent{k, name, drawer})
	f.mu.Unlock()
}

func (f *flow) addItems(items []*plan.Item) {
	for _, it := range items {
		f.add(it.Kind, it.Name, it.Drawer)
	}
}

// moved 給 mover 用，它只知道檔名。
func (f *flow) moved(name, drawer string) { f.add(kind.Of(name).String(), name, drawer) }

func (f *flow) since(n int) (map[string]int, []flowEvent) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n = min(max(n, 0), len(f.events))
	return f.kinds, append([]flowEvent{}, f.events[n:]...)
}

func pileOf(p *plan.Plan, moves []mover.Move) map[string]int {
	byID := make(map[int]string, len(p.Items))
	for _, it := range p.Items {
		byID[it.ID] = it.Name
	}
	m := map[string]int{}
	for _, mv := range moves {
		if n, ok := byID[mv.ID]; ok {
			m[kind.Of(n).String()]++
		}
	}
	return m
}
