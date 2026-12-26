package changequeue

import (
	"sort"
	"strings"
)

const (
	BlockerDependencyCycle   = "dependency-cycle"
	BlockerDependencyMissing = "dependency-missing"
)

type graphNode struct {
	key      string
	changeID string
	taskID   string
	deps     []string
}

// ValidateDependencyGraph checks change/task dependency references for missing
// targets and cycles. knownChanges holds change IDs that exist outside the
// active parsed set (for example archived/delivered changes); references to them
// are valid and treated as already delivered. The returned blockers are
// deterministic and ordered.
func ValidateDependencyGraph(changes []Change, knownChanges map[string]bool) []Blocker {
	changeByID := map[string]Change{}
	taskExists := map[string]map[string]bool{}
	for _, change := range changes {
		changeByID[change.ID] = change
		taskExists[change.ID] = map[string]bool{}
		for _, task := range change.Tasks {
			taskExists[change.ID][task.ID] = true
		}
	}
	changeExists := func(id string) bool {
		if _, ok := changeByID[id]; ok {
			return true
		}
		return knownChanges[id]
	}
	resolve := func(changeID string, ref string) (target string, targetChange string, targetTask string, ok bool) {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			return "", "", "", false
		}
		if strings.Contains(ref, ":") {
			parts := strings.SplitN(ref, ":", 2)
			if !changeExists(parts[0]) {
				return "", "", "", false
			}
			if tasks, parsed := taskExists[parts[0]]; parsed {
				if !tasks[parts[1]] {
					return "", "", "", false
				}
				return "task:" + parts[0] + ":" + parts[1], parts[0], parts[1], true
			}
			// Archived/known change: reference is valid but not part of the graph.
			return "known:" + ref, parts[0], parts[1], true
		}
		if taskExists[changeID][ref] {
			return "task:" + changeID + ":" + ref, changeID, ref, true
		}
		if changeExists(ref) {
			return "change:" + ref, ref, "", true
		}
		return "", "", "", false
	}

	nodes := map[string]*graphNode{}
	addNode := func(key, changeID, taskID string) *graphNode {
		if node, ok := nodes[key]; ok {
			return node
		}
		node := &graphNode{key: key, changeID: changeID, taskID: taskID}
		nodes[key] = node
		return node
	}
	blockers := []Blocker{}
	seenBlockers := map[string]bool{}
	addMissing := func(changeID, taskID, ref string) {
		blocker := Blocker{Kind: BlockerDependencyMissing, ChangeID: changeID, TaskID: taskID, Reason: "dependency missing: " + strings.TrimSpace(ref)}
		if !seenBlockers[blocker.Key()] {
			seenBlockers[blocker.Key()] = true
			blockers = append(blockers, blocker)
		}
	}
	wire := func(node *graphNode, refs []string) {
		for _, ref := range refs {
			target, _, _, ok := resolve(node.changeID, ref)
			if !ok {
				addMissing(node.changeID, node.taskID, ref)
				continue
			}
			node.deps = append(node.deps, target)
			// Depending on a change means depending on all of its tasks as well,
			// so cycles through change-level references are detected.
			if strings.HasPrefix(target, "change:") {
				changeID := strings.TrimPrefix(target, "change:")
				if tasks, parsed := taskExists[changeID]; parsed {
					names := make([]string, 0, len(tasks))
					for name := range tasks {
						names = append(names, name)
					}
					sort.Strings(names)
					for _, name := range names {
						node.deps = append(node.deps, "task:"+changeID+":"+name)
					}
				}
			}
		}
	}

	// Pre-create all parsed nodes so edges can point at them.
	for _, change := range changes {
		addNode("change:"+change.ID, change.ID, "")
		for _, task := range change.Tasks {
			addNode("task:"+change.ID+":"+task.ID, change.ID, task.ID)
		}
	}
	for _, change := range changes {
		changeNode := addNode("change:"+change.ID, change.ID, "")
		wire(changeNode, change.Dependencies)
		for _, task := range change.Tasks {
			taskNode := addNode("task:"+change.ID+":"+task.ID, change.ID, task.ID)
			wire(taskNode, change.Dependencies)
			wire(taskNode, task.Dependencies)
		}
	}

	// Detect cycles with deterministic DFS over sorted node keys.
	keys := make([]string, 0, len(nodes))
	for key := range nodes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, node := range nodes {
		sort.Strings(node.deps)
	}
	const (
		white = 0
		gray  = 1
		black = 2
	)
	color := map[string]int{}
	stack := []string{}
	cycleSets := []map[string]bool{}
	addCycle := func(cycle []string) {
		set := map[string]bool{}
		for _, node := range cycle {
			set[node] = true
		}
		for _, existing := range cycleSets {
			for node := range set {
				if existing[node] {
					return // same strongly-connected cycle already reported
				}
			}
		}
		cycleSets = append(cycleSets, set)
		// Rotate so the lexicographically smallest node starts the cycle for stability.
		minIndex := 0
		for i := 1; i < len(cycle); i++ {
			if cycle[i] < cycle[minIndex] {
				minIndex = i
			}
		}
		rotated := append(append([]string{}, cycle[minIndex:]...), cycle[:minIndex]...)
		rotated = append(rotated, rotated[0])
		reason := "dependency cycle: " + strings.Join(rotated, " -> ")
		first := nodes[cycle[minIndex]]
		blocker := Blocker{Kind: BlockerDependencyCycle, ChangeID: first.changeID, TaskID: first.taskID, Reason: reason}
		if !seenBlockers[blocker.Key()] {
			seenBlockers[blocker.Key()] = true
			blockers = append(blockers, blocker)
		}
	}
	var visit func(key string)
	visit = func(key string) {
		node := nodes[key]
		if node == nil {
			return
		}
		color[key] = gray
		stack = append(stack, key)
		for _, dep := range node.deps {
			if _, ok := nodes[dep]; !ok {
				continue
			}
			switch color[dep] {
			case white:
				visit(dep)
			case gray:
				index := 0
				for i, item := range stack {
					if item == dep {
						index = i
						break
					}
				}
				addCycle(append([]string{}, stack[index:]...))
			}
		}
		stack = stack[:len(stack)-1]
		color[key] = black
	}
	for _, key := range keys {
		if color[key] == white {
			visit(key)
		}
	}
	sort.SliceStable(blockers, func(i, j int) bool {
		if blockers[i].Kind != blockers[j].Kind {
			return blockers[i].Kind < blockers[j].Kind
		}
		if blockers[i].ChangeID != blockers[j].ChangeID {
			return blockers[i].ChangeID < blockers[j].ChangeID
		}
		if blockers[i].TaskID != blockers[j].TaskID {
			return blockers[i].TaskID < blockers[j].TaskID
		}
		return blockers[i].Reason < blockers[j].Reason
	})
	return blockers
}
