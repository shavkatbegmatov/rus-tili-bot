package webapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestStoriesFlowAndNoAnswerLeak(t *testing.T) {
	srv := setupTestServer(t, true)
	h := srv.Handler()

	listRec := serve(t, h, http.MethodGet, "/api/v1/stories", nil, nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET stories: %d %s", listRec.Code, listRec.Body.String())
	}
	var listResp struct {
		Stories []struct {
			ID string `json:"id"`
		} `json:"stories"`
	}
	_ = json.Unmarshal(listRec.Body.Bytes(), &listResp)
	if len(listResp.Stories) < 12 {
		t.Fatalf("expected >= 12 stories, got %d", len(listResp.Stories))
	}

	getRec := serve(t, h, http.MethodGet, "/api/v1/stories/st_a1_01", nil, nil)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET story: %d %s", getRec.Code, getRec.Body.String())
	}
	if strings.Contains(getRec.Body.String(), "correct_index") {
		t.Fatal("story endpoint leaked correct_index")
	}

	st := srv.catalog.StoryByID["st_a1_01"]
	answers := make([]map[string]any, 0, len(st.Questions))
	for _, q := range st.Questions {
		answers = append(answers, map[string]any{"question_id": q.ID, "selected_index": q.CorrectIndex})
	}
	subRec := serve(t, h, http.MethodPost, "/api/v1/stories/st_a1_01/submit", map[string]any{"answers": answers}, nil)
	if subRec.Code != http.StatusOK {
		t.Fatalf("submit story: %d %s", subRec.Code, subRec.Body.String())
	}
	var subResp struct {
		Score          int  `json:"score"`
		NewlyCompleted bool `json:"newly_completed"`
		XPAwarded      int  `json:"xp_awarded"`
	}
	_ = json.Unmarshal(subRec.Body.Bytes(), &subResp)
	if subResp.Score != 3 || !subResp.NewlyCompleted || subResp.XPAwarded != st.XPReward {
		t.Fatalf("unexpected story submit: %+v", subResp)
	}
	// Second submit pays 0 XP.
	sub2 := serve(t, h, http.MethodPost, "/api/v1/stories/st_a1_01/submit", map[string]any{"answers": answers}, nil)
	_ = json.Unmarshal(sub2.Body.Bytes(), &subResp)
	if subResp.NewlyCompleted || subResp.XPAwarded != 0 {
		t.Fatalf("second story submit should pay 0 XP: %+v", subResp)
	}
}
