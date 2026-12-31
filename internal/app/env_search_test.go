package app

import (
	"slices"
	"testing"

	"fg-b/internal/apitypes"
)

func TestAccountLabelMemoAndSearchPrecompute(t *testing.T) {
	a := newTestApp()
	a.accounts.Set([]apitypes.Account{
		{ID: 11, AccountType: "Twitter", Username: "Alice"},
		{ID: 12, AccountType: "Gmail", Username: "Bob"},
	})
	a.envs.Set([]envRow{
		{RecordID: 1, ProfileName: "shop-one", AccountIDs: []int64{11}},
		{RecordID: 2, ProfileName: "shop-two", AccountIDs: []int64{12, 11}},
		{RecordID: 3, ProfileName: "plain"},
	})

	// Direct label lookups resolve via cache and skip unknown IDs.
	if got := a.envAccountLabels([]int64{11, 999}); !slices.Equal(got, a.envAccountLabels([]int64{11})) || len(got) != 1 {
		t.Fatalf("labels for [11,999] = %v", got)
	}

	// Search by bound account label is case-insensitive.
	a.envQuery.Set("alice")
	if got := a.visibleEnvs.Peek(); len(got) != 2 || got[0].RecordID != 1 || got[1].RecordID != 2 {
		t.Fatalf("search alice = %+v", got)
	}

	// Changing only the search query must reuse the precomputed search slice.
	s1 := a.envSearchTexts.Peek()
	a.envQuery.Set("alice")
	s2 := a.envSearchTexts.Peek()
	if len(s1) == 0 || &s1[0] != &s2[0] {
		t.Fatal("envSearchTexts was recomputed on query change")
	}

	// Search by second account's label narrows to its bound rows.
	a.envQuery.Set("gmail · bob")
	if got := a.visibleEnvs.Peek(); len(got) != 1 || got[0].RecordID != 2 {
		t.Fatalf("search by gmail label = %+v", got)
	}

	// Renaming/deleting accounts invalidates label map and search haystack.
	a.accounts.Set([]apitypes.Account{{ID: 11, AccountType: "Twitter", Username: "NewHandle"}})
	a.envQuery.Set("newhandle")
	if got := a.visibleEnvs.Peek(); len(got) != 2 {
		t.Fatalf("search newhandle after account update = %+v", got)
	}
	a.envQuery.Set("alice")
	if got := a.visibleEnvs.Peek(); len(got) != 0 {
		t.Fatalf("stale label still matched after rename: %+v", got)
	}
	if got := a.envAccountLabels([]int64{12}); len(got) != 0 {
		t.Fatalf("deleted account still produced label %v", got)
	}
}
