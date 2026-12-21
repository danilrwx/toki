// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package terminal

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

const clusterFlow = `flowchart LR
 subgraph A["Кластер A — основной"]
 VM1["VirtualMachine<br/>Running"]
 VD1["VirtualDisk OS"]
 VD2["VirtualDisk Data"]
 PVC1[("PVC OS")]
 PVC2[("PVC Data")]
 SF1["Storage Foundation<br/>Primary"]
 VM1 --> VD1 --> PVC1
 VM1 --> VD2 --> PVC2
 PVC1 --> SF1
 PVC2 --> SF1
 end
 subgraph B["Кластер B — резервный"]
 VM2["VirtualMachine<br/>Заблокирована для запуска"]
 VD3["VirtualDisk OS<br/>Replica"]
 VD4["VirtualDisk Data<br/>Replica"]
 PVC3[("PVC OS")]
 PVC4[("PVC Data")]
 SF2["Storage Foundation<br/>Secondary"]
 VM2 -.-> VD3 -.-> PVC3
 VM2 -.-> VD4 -.-> PVC4
 SF2 --> PVC3
 SF2 --> PVC4
 end
 VM1 -. "Конфигурация ВМ" .-> VM2
 VD1 -. "Конфигурация диска" .-> VD3
 VD2 -. "Конфигурация диска" .-> VD4
 SF1 == "DRBD" ==> SF2
`

func TestMermaidClusters(t *testing.T) {
	view, b := LayoutReply("```mermaid\n"+clusterFlow+"```", 140)
	text := ansi.Strip(view)

	narrow := renderMermaid(clusterFlow, 75)
	if strings.Count(narrow, "▶") != 16 {
		t.Fatal("lost links after resize")
	}

	for _, row := range strings.Split(narrow, "\n") {
		if ansi.StringWidth(row) > 75 {
			t.Fatal("overflow", row)
		}
	}

	for _, want := range []string{"Кластер A", "Кластер B", "Заблокирована для запуска", "┄┄▶", "VM1 ┄ Конфигурация ВМ ┄▶ VM2", "SF1 ═ DRBD ═▶ SF2"} {
		if !strings.Contains(text, want) {
			t.Fatal(want)
		}
	}

	if len(b) != 1 || b[0].Text != clusterFlow || !strings.Contains(strings.Split(text, "\n")[b[0].Row], "Copy") || strings.Count(text, "▶") != 16 {
		t.Fatal("wrong links or payload")
	}
}

func TestFlowDirections(t *testing.T) {
	for direction, tip := range map[string]string{"TD": "▼", "TB": "▼", "BT": "▲", "LR": "▶", "RL": "◀"} {
		view := renderMermaid("graph "+direction+"\nA[Start] -->|yes| B[End]", 60)
		if !strings.Contains(view, tip) || !strings.Contains(view, "yes") || (strings.Index(view, "Start") > strings.Index(view, "End")) != (direction == "BT" || direction == "RL") {
			t.Fatal(view)
		}
	}
}

func TestMermaidFallback(t *testing.T) {
	for _, raw := range []string{"sequenceDiagram\nA->>B: hi", "graph LR\nA --> B\nstyle A fill:red", "graph TD\nsubgraph test\nA", "graph TD\nA -->", "graph LR\nA[\x1b[2J]", "graph LR\nA[" + strings.Repeat("x", 500) + "]"} {
		if renderMermaid(raw, 40) != "" {
			t.Fatal("accepted unsupported flow")
		}

		view, b := LayoutReply("```mermaid\n"+raw+"\n```", 40)
		if !strings.Contains(view, strings.Split(raw, "\n")[0]) || len(b) != 1 || b[0].Text != raw+"\n" {
			t.Fatal("lost source")
		}
	}
}
