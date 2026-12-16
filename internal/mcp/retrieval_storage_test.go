package mcp

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func openRetrievalTestDB(t *testing.T) string {
	t.Helper()
	CloseDB()
	path := filepath.Join(t.TempDir(), "memory.db")
	if err := InitDB(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(CloseDB)
	previous := getBufferedEmbeddingProvider()
	SetBufferedEmbeddingProvider(BufferedEmbeddingProvider{ModelName: "test", BuildWithUsage: func(text string, _ BufferedEmbeddingUsage) ([]float64, string, error) {
		if strings.Contains(text, "beta") {
			return []float64{0, 1}, "test", nil
		}
		return []float64{1, 0}, "test", nil
	}})
	t.Cleanup(func() { SetBufferedEmbeddingProvider(previous); SetMemoryChoiceProvider(nil) })
	return path
}

func TestDatabaseBackupIncludesWAL(t *testing.T) {
	path := openRetrievalTestDB(t)
	if _, err := InsertMemory("alice", "alpha private memory"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path + "-wal"); err != nil || info.Size() == 0 {
		t.Fatalf("expected active WAL: %v", err)
	}
	backup, err := BackupDatabase("test")
	if err != nil {
		t.Fatal(err)
	}
	connection, err := sql.Open("sqlite", backup)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	var content string
	if err := connection.QueryRow(`SELECT full_text FROM memories WHERE user_id='alice'`).Scan(&content); err != nil {
		t.Fatal(err)
	}
	if content != "alpha private memory" {
		t.Fatal(content)
	}
	info, _ := os.Stat(backup)
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("backup permissions: %v", info.Mode())
	}
	if _, err := BackupSQLiteFile(path, "relocation test"); err != nil {
		t.Fatal(err)
	}
}

func TestRetrievalMigrationBacksUpBeforeConversionAndIsIdempotent(t *testing.T) {
	path := openRetrievalTestDB(t)
	if _, err := InsertMemory("alice", "alpha"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE memory_chunk_embeddings SET embedding_blob=NULL; DELETE FROM app_meta WHERE key='retrieval_storage_version'`); err != nil {
		t.Fatal(err)
	}
	CloseDB()
	if err := InitDB(path); err != nil {
		t.Fatal(err)
	}
	backups, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "backups", "*.bak"))
	if len(backups) != 1 {
		t.Fatalf("backups: %v", backups)
	}
	old, err := sql.Open("sqlite", backups[0])
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	var oldBlob, newBlob []byte
	if err := old.QueryRow(`SELECT embedding_blob FROM memory_chunk_embeddings`).Scan(&oldBlob); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT embedding_blob FROM memory_chunk_embeddings`).Scan(&newBlob); err != nil {
		t.Fatal(err)
	}
	if len(oldBlob) != 0 || len(newBlob) != 8 {
		t.Fatalf("old/new blobs: %d/%d", len(oldBlob), len(newBlob))
	}
	CloseDB()
	if err := InitDB(path); err != nil {
		t.Fatal(err)
	}
	backups, _ = filepath.Glob(filepath.Join(filepath.Dir(path), "backups", "*.bak"))
	if len(backups) != 1 {
		t.Fatalf("repeat migration made backup: %v", backups)
	}
}

func TestBackupFailurePreventsMigration(t *testing.T) {
	path := openRetrievalTestDB(t)
	if _, err := InsertMemory("alice", "alpha"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE memory_chunk_embeddings SET embedding_blob=NULL; DELETE FROM app_meta WHERE key='retrieval_storage_version'`); err != nil {
		t.Fatal(err)
	}
	CloseDB()
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "backups"), []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := InitDB(path); err == nil {
		t.Fatal("migration succeeded without backup")
	}
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	var blob []byte
	if err := old.QueryRow(`SELECT embedding_blob FROM memory_chunk_embeddings`).Scan(&blob); err != nil {
		t.Fatal(err)
	}
	if len(blob) != 0 {
		t.Fatal("migration modified source after failed backup")
	}
}

func TestInvalidLegacyVectorKeepsSourceAndCanBeReindexed(t *testing.T) {
	path := openRetrievalTestDB(t)
	if _, err := InsertMemory("alice", "alpha"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE memory_chunk_embeddings SET embedding_json='',embedding_blob=NULL; DELETE FROM app_meta WHERE key='retrieval_storage_version'`); err != nil {
		t.Fatal(err)
	}
	CloseDB()
	if err := InitDB(path); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM memories WHERE user_id='alice'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("source lost: %d %v", count, err)
	}
	if err := ReindexStoredEmbeddings("test", func(string) ([]float64, string, error) { return []float64{1, 0}, "test", nil }); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM memory_chunk_embeddings WHERE length(embedding_blob)=8`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("invalid vector not repaired: %d %v", count, err)
	}
}

func TestMigrationAddsBlobColumnToOlderSchema(t *testing.T) {
	path := openRetrievalTestDB(t)
	if _, err := InsertMemory("alice", "alpha"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"json", "insert", "delete", "update"} {
		if _, err := db.Exec(`DROP TRIGGER IF EXISTS retrieval_memory_chunk_embeddings_` + name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`ALTER TABLE memory_chunk_embeddings DROP COLUMN embedding_blob; DELETE FROM app_meta WHERE key='retrieval_storage_version'`); err != nil {
		t.Fatal(err)
	}
	CloseDB()
	if err := InitDB(path); err != nil {
		t.Fatal(err)
	}
	var size int
	if err := db.QueryRow(`SELECT length(embedding_blob) FROM memory_chunk_embeddings`).Scan(&size); err != nil || size != 8 {
		t.Fatalf("old column migration: %d %v", size, err)
	}
	backups, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "backups", "*.bak"))
	if len(backups) != 1 {
		t.Fatal(backups)
	}
}

func TestVectorCacheIsolationInvalidationAndModelMismatch(t *testing.T) {
	openRetrievalTestDB(t)
	alice, err := InsertMemory("alice", "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := InsertMemory("bob", "alpha secret"); err != nil {
		t.Fatal(err)
	}
	results, err := searchMemoryChunkMatchesVector("alice", "alpha", 8)
	if err != nil || len(results) != 1 || results[0].ID != alice {
		t.Fatalf("isolation: %+v %v", results, err)
	}
	if _, err := db.Exec(`UPDATE memory_chunk_embeddings SET embedding_json='[0,1]' WHERE chunk_id IN (SELECT id FROM memory_chunks WHERE user_id='alice')`); err != nil {
		t.Fatal(err)
	}
	results, err = searchMemoryChunkMatchesVector("alice", "alpha", 8)
	if err != nil || len(results) != 0 {
		t.Fatalf("stale cache/blob: %+v %v", results, err)
	}
	results, err = searchMemoryChunkMatchesVector("alice", "beta", 8)
	if err != nil || len(results) != 1 {
		t.Fatalf("updated vector: %+v %v", results, err)
	}
	SetBufferedEmbeddingProvider(BufferedEmbeddingProvider{ModelName: "other", Build: func(string) ([]float64, string, error) { return []float64{0, 1}, "other", nil }})
	results, err = searchMemoryChunkMatchesVector("alice", "beta", 8)
	if err != nil || len(results) != 0 {
		t.Fatalf("mixed embedding models: %+v %v", results, err)
	}
	if err := DeleteMemory("alice", alice); err != nil {
		t.Fatal(err)
	}
	results, err = searchMemoryChunkMatchesVector("alice", "beta", 8)
	if err != nil || len(results) != 0 {
		t.Fatalf("deleted cached row: %+v %v", results, err)
	}
}

func TestReindexFailurePreservesLiveVectors(t *testing.T) {
	openRetrievalTestDB(t)
	if _, err := InsertMemory("alice", "alpha"); err != nil {
		t.Fatal(err)
	}
	if _, err := InsertMemory("alice", "beta"); err != nil {
		t.Fatal(err)
	}
	calls := 0
	err := ReindexStoredEmbeddings("new", func(string) ([]float64, string, error) {
		calls++
		if calls == 2 {
			return nil, "", errors.New("inference failed")
		}
		return []float64{1, 0}, "new", nil
	})
	if err == nil {
		t.Fatal("expected failed inference")
	}
	var count int
	db.QueryRow(`SELECT count(*) FROM memory_chunk_embeddings WHERE embedding_model='test'`).Scan(&count)
	if count != 2 {
		t.Fatalf("live vectors replaced on failure: %d", count)
	}
	err = ReindexStoredEmbeddings("new", func(string) ([]float64, string, error) { return []float64{0, 1}, "new", nil })
	if err != nil {
		t.Fatal(err)
	}
	db.QueryRow(`SELECT count(*) FROM memory_chunk_embeddings WHERE embedding_model='new' AND length(embedding_blob)=8`).Scan(&count)
	if count != 2 {
		t.Fatalf("successful activation: %d", count)
	}
}

func TestReindexRejectsConcurrentMemoryChanges(t *testing.T) {
	openRetrievalTestDB(t)
	if _, err := InsertMemory("alice", "alpha"); err != nil {
		t.Fatal(err)
	}
	err := ReindexStoredEmbeddings("new", func(string) ([]float64, string, error) {
		_, err := db.Exec(`UPDATE memory_chunks SET chunk_text='changed' WHERE user_id='alice'`)
		return []float64{0, 1}, "new", err
	})
	if err == nil {
		t.Fatal("activated embeddings built from stale sources")
	}
	var model string
	db.QueryRow(`SELECT embedding_model FROM memory_chunk_embeddings`).Scan(&model)
	if model != "test" {
		t.Fatal(model)
	}
}

func TestChatTurnSemanticMatchRespectsScopeAndProviderChanges(t *testing.T) {
	previous := getBufferedEmbeddingProvider()
	t.Cleanup(func() { SetBufferedEmbeddingProvider(previous) })
	SetBufferedEmbeddingProvider(BufferedEmbeddingProvider{
		ModelName: "chat-test",
		BuildWithUsage: func(string, BufferedEmbeddingUsage) ([]float64, string, error) {
			return []float64{1, 0}, "chat-test", nil
		},
	})
	candidates := []string{"서비스 인프라를 이전할 계획입니다."}
	if got := MatchChatTurn("alice/session", "마이그레이션", candidates, true); got != -1 {
		t.Fatalf("cold cache returned semantic hit: %d", got)
	}
	select {
	case chatTurnIndexSlot <- struct{}{}:
	case <-time.After(time.Second):
		t.Fatal("turn indexing did not finish")
	}
	defer func() { <-chatTurnIndexSlot }()
	if got := MatchChatTurn("alice/session", "마이그레이션", candidates, true); got != 0 {
		t.Fatalf("warm cache did not return semantic hit: %d", got)
	}
	if got := MatchChatTurn("bob/session", "마이그레이션", candidates, true); got != -1 {
		t.Fatalf("semantic cache crossed conversation scope: %d", got)
	}
	SetBufferedEmbeddingProvider(getBufferedEmbeddingProvider())
	if got := MatchChatTurn("alice/session", "마이그레이션", candidates, true); got != -1 {
		t.Fatalf("provider replacement reused a stale vector: %d", got)
	}
}

func TestQueryEmbeddingReusedAcrossSourcesAndResetOnProviderChange(t *testing.T) {
	openRetrievalTestDB(t)
	if _, err := InsertMemory("alice", "alpha"); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveSavedTurn("alice", "alpha question", "alpha answer"); err != nil {
		t.Fatal(err)
	}
	calls := 0
	provider := BufferedEmbeddingProvider{ModelName: "test", BuildWithUsage: func(string, BufferedEmbeddingUsage) ([]float64, string, error) {
		calls++
		return []float64{1, 0}, "test", nil
	}}
	SetBufferedEmbeddingProvider(provider)
	if _, err := buildMemoryCandidatesMode("alice", "alpha", 8, false); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("query embeddings=%d, want 1", calls)
	}
	SetBufferedEmbeddingProvider(provider)
	queryEmbedding("alpha")
	if calls != 2 {
		t.Fatal("provider change retained query cache")
	}
	context := FastMemoryContext("alice", "alpha")
	if context.UsedSynthesis || context.Context == "" || !strings.Contains(context.Context, "saved_turn") {
		t.Fatalf("missing raw memory/saved turn context: %+v", context)
	}
	SetBufferedEmbeddingProvider(provider)
	calls = 0
	context = FastMemoryContextWithOptions("alice", "alpha", false)
	if calls != 0 || context.Context == "" {
		t.Fatalf("disabled embeddings should use FTS without inference: calls=%d context=%+v", calls, context)
	}
}

func TestReindexPublishesProviderBeforeQueuedWrites(t *testing.T) {
	openRetrievalTestDB(t)
	if _, err := InsertMemory("alice", "alpha"); err != nil {
		t.Fatal(err)
	}
	provider := BufferedEmbeddingProvider{ModelName: "new", Build: func(string) ([]float64, string, error) { return []float64{0, 1}, "new", nil }}
	if err := ReindexStoredEmbeddings("new", provider.Build, provider); err != nil {
		t.Fatal(err)
	}
	if _, err := InsertMemory("alice", "new memory"); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM memory_chunk_embeddings WHERE embedding_model='new'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("new writes used previous model: %d", count)
	}
}

func TestAutomaticMemoryContextRequiresCurrentSubject(t *testing.T) {
	openRetrievalTestDB(t)
	for _, text := range []string{
		"User: 이름은 뭐야?\nAssistant: 이전 별칭입니다.",
		"타이탄 이름 생성기 안내",
		"남산타워 명칭은 시기에 따라 달라졌다.",
	} {
		if _, err := InsertMemory("alice", text); err != nil {
			t.Fatal(err)
		}
	}
	matched := FastMemoryContextWithOptions("alice", "남산타워 이름 변천사", false)
	if !strings.Contains(matched.Context, "남산타워") || strings.Contains(matched.Context, "이전 별칭") || strings.Contains(matched.Context, "타이탄") {
		t.Fatalf("wrong automatic evidence: %s", matched.Context)
	}
	unrelated := FastMemoryContextWithOptions("alice", "세종대왕 이름 변천사", false)
	if unrelated.Context != "" {
		t.Fatalf("unrelated turn inherited automatic evidence: %s", unrelated.Context)
	}
}

func TestFastMemoryContextJevChoiceIncludesNoneAndReranksByProbability(t *testing.T) {
	openRetrievalTestDB(t)
	id1, err := InsertMemory("alice", "프로젝트 알파 일정은 5월입니다.")
	if err != nil {
		t.Fatal(err)
	}
	id2, err := InsertMemory("alice", "프로젝트 알파 담당자는 민수입니다.")
	if err != nil {
		t.Fatal(err)
	}

	var sawNone bool
	var maxCriteriaLen int
	SetMemoryChoiceProvider(func(query string, criteria map[string]string) (string, map[string]float64, error) {
		_, sawNone = criteria["none"]
		maxCriteriaLen = len(criteria)
		return fmt.Sprint(id2), map[string]float64{
			"none":           0.05,
			fmt.Sprint(id1):  0.15,
			fmt.Sprint(id2):  0.80,
		}, nil
	})
	defer SetMemoryChoiceProvider(nil)

	res := FastMemoryContextWithOptions("alice", "프로젝트 알파 담당자", true)
	if !sawNone {
		t.Fatal("expected 'none' option in memory choice criteria")
	}
	if maxCriteriaLen > 7 {
		t.Fatalf("expected capped criteria (<= 6 candidates + none), got %d", maxCriteriaLen)
	}
	idx1 := strings.Index(res.Context, "5월")
	idx2 := strings.Index(res.Context, "민수")
	if idx2 < 0 || (idx1 >= 0 && idx2 > idx1) {
		t.Fatalf("expected higher-probability memory to be ranked first:\n%s", res.Context)
	}
}

func TestMatchChatTurnWarmsMultipleMissingCandidates(t *testing.T) {
	resetChatTurnVectors()
	t.Cleanup(resetChatTurnVectors)
	prev := getBufferedEmbeddingProvider()
	t.Cleanup(func() { SetBufferedEmbeddingProvider(prev) })

	SetBufferedEmbeddingProvider(BufferedEmbeddingProvider{
		ModelName: "test-embed",
		BuildWithUsage: func(text string, usage BufferedEmbeddingUsage) ([]float64, string, error) {
			return []float64{1, 0}, "test-embed", nil
		},
	})

	candidates := []string{"첫 번째 대화 턴", "두 번째 대화 턴", "세 번째 대화 턴", "네 번째 대화 턴", "다섯 번째 대화 턴"}
	_ = MatchChatTurn("scope-1", "관련 질문", candidates, true)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		chatTurnVectors.Lock()
		n := len(chatTurnVectors.entries)
		chatTurnVectors.Unlock()
		if n >= 4 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	chatTurnVectors.Lock()
	got := len(chatTurnVectors.entries)
	chatTurnVectors.Unlock()
	t.Fatalf("expected up to 4 missing turns warmed in background, got %d", got)
}


func TestContextStickinessPrevention(t *testing.T) {
	openRetrievalTestDB(t)
	id, err := InsertMemory("alice", "User: 정선 아리랑은 다른 아리랑과 다른가?\nAssistant: 네, 정선아리랑은 가장 오래된 원형으로 지금도 전승되고 있습니다.")
	if err != nil {
		t.Fatal(err)
	}

	// 1. Topic dismissal must not pull the dismissed topic back into context.
	for _, msg := range []string{"ㅋㅋㅋ 정선 아리랑은 이제 그만", "아리랑 얘기는 잊어버려!", "다른 얘기 하자"} {
		res := FastMemoryContextWithOptions("alice", msg, false)
		if res.Context != "" {
			t.Fatalf("expected empty context for dismissal %q, got:\n%s", msg, res.Context)
		}
	}

	// 2. Generic conversational prompts must not pull Jeongseon Arirang.
	for _, msg := range []string{"지금 너는 추론양 조절이 가능하니?", "오... 고마워", "테스트!", "농담이나 하나 해봐"} {
		res := FastMemoryContextWithOptions("alice", msg, false)
		if res.Context != "" {
			t.Fatalf("expected empty context for generic prompt %q, got:\n%s", msg, res.Context)
		}
	}

	// 3. When JEV rejects with high-confidence 'none', weak FTS-only hits must be dropped.
	SetMemoryChoiceProvider(func(query string, criteria map[string]string) (string, map[string]float64, error) {
		return "none", map[string]float64{
			"none":          0.92,
			fmt.Sprint(id):  0.08,
		}, nil
	})
	defer SetMemoryChoiceProvider(nil)
	rejected := FastMemoryContextWithOptions("alice", "정선 날씨 알려줘", true)
	if rejected.Context != "" {
		t.Fatalf("expected JEV none rejection to drop FTS-only hit, got:\n%s", rejected.Context)
	}

	// 4. MatchChatTurn must not pull older turn on generic/dismissal prompts, but must match genuine follow-up.
	candidates := []string{
		"정선 아리랑은 다른 아리랑과 다른가?\n네, 정선아리랑은 가장 오래된 원형으로 지금도 전승되고 있습니다.",
	}
	for _, q := range []string{"지금 너는 추론양 조절이 가능하니?", "ㅋㅋㅋ 정선 아리랑은 이제 그만", "농담이나 하나 해봐"} {
		if got := MatchChatTurn("alice/s1", q, candidates, false); got != -1 {
			t.Fatalf("expected MatchChatTurn(%q)=-1, got %d", q, got)
		}
	}
	if got := MatchChatTurn("alice/s1", "정선아리랑 원형에 대해 더 알려줘", candidates, false); got != 0 {
		t.Fatalf("expected genuine follow-up to match candidate 0, got %d", got)
	}
}

func TestSemanticMemoryNeedsIndependentConfirmation(t *testing.T) {
	for _, tc := range []struct {
		selected          string
		confidence, score float64
		want              int
	}{
		{"1", .9, .88, 1}, {"none", .9, .88, 0}, {"1", .35, .88, 0}, {"1", .95, .48, 0}, {"error", 0, .9, 0},
	} {
		candidates := []memoryCandidate{{MemoryID: 1, Snippet: "카페인에 민감해", VectorScore: tc.score}, {MemoryID: 2, Snippet: "친구는 커피를 좋아해", VectorScore: .91}}
		got := rankAutomaticMemories("밤에 마실 음료 추천해줘", []string{"음료"}, candidates, func(_ string, _ map[string]string) (string, map[string]float64, error) {
			if tc.selected == "error" {
				return "", nil, errors.New("offline")
			}
			return tc.selected, map[string]float64{tc.selected: tc.confidence, "2": .25}, nil
		})
		if len(got) != tc.want || (len(got) > 0 && got[0].MemoryID != 1) {
			t.Errorf("case %+v: %v", tc, got)
		}
	}
}
