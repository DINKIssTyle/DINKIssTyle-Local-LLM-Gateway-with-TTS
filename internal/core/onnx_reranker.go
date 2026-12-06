package core

import (
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	ort "github.com/yalue/onnxruntime_go"
)

const (
	onnxRerankerModelID                  = "jina-reranker-v2-base-multilingual"
	onnxRerankerModelKey                 = "reranker:" + onnxRerankerModelID
	onnxRerankerModelFile                = "model_int8.onnx"
	onnxRerankerTokenizerFile            = "tokenizer.json"
	onnxRerankerModelURL                 = "https://huggingface.co/jinaai/jina-reranker-v2-base-multilingual"
	onnxRerankerMaxTokens                = 512
	onnxRerankerMemoryRelevanceThreshold = 0.35
)

type onnxRerankerRuntime struct {
	mu        sync.Mutex
	session   *ort.DynamicAdvancedSession
	tokenizer *unigramTokenizer
	maxTokens int
	ready     bool
	message   string
}

var onnxReranker = &onnxRerankerRuntime{
	maxTokens: onnxRerankerMaxTokens,
	message:   "Cross-encoder reranker is not installed yet.",
}

func getONNXRerankerInstallDir() string {
	return joinAppDataPath(assetsDirName, "reranker", onnxRerankerModelID)
}

func isONNXRerankerInstalled() bool {
	dir := getONNXRerankerInstallDir()
	for _, name := range []string{onnxRerankerModelFile, onnxRerankerTokenizerFile} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			return false
		}
	}
	return true
}

func (r *onnxRerankerRuntime) Load() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.session != nil && r.tokenizer != nil && r.ready {
		return nil
	}
	if !isONNXRerankerInstalled() {
		r.ready = false
		r.message = "Cross-encoder reranker files are not installed yet."
		return fmt.Errorf("onnx reranker files missing")
	}
	if err := InitializeONNXRuntime(); err != nil {
		r.ready = false
		r.message = fmt.Sprintf("ONNX Runtime init failed: %v", err)
		return err
	}
	dir := getONNXRerankerInstallDir()
	tok, err := loadUnigramTokenizer(filepath.Join(dir, onnxRerankerTokenizerFile))
	if err != nil {
		r.ready = false
		r.message = fmt.Sprintf("Failed to load reranker tokenizer: %v", err)
		return err
	}
	session, err := ort.NewDynamicAdvancedSession(
		filepath.Join(dir, onnxRerankerModelFile),
		[]string{"input_ids", "attention_mask"},
		[]string{"logits"},
		nil,
	)
	if err != nil {
		r.ready = false
		r.message = fmt.Sprintf("Failed to load reranker ONNX model: %v", err)
		return err
	}
	if r.session != nil {
		_ = r.session.Destroy()
	}
	r.tokenizer = tok
	r.session = session
	r.maxTokens = onnxRerankerMaxTokens
	r.ready = true
	r.message = "ONNX Cross-Encoder Reranker is ready (Windows/Linux/macOS)."
	log.Printf("[ONNX-Reranker] Loaded %s from %s", onnxRerankerModelID, dir)
	return nil
}

func (r *onnxRerankerRuntime) Reload() error {
	r.Close()
	return r.Load()
}

func (r *onnxRerankerRuntime) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.session != nil {
		_ = r.session.Destroy()
		r.session = nil
	}
	r.tokenizer = nil
	r.ready = false
}

func (r *onnxRerankerRuntime) IsReady() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ready && r.session != nil && r.tokenizer != nil
}

func (r *onnxRerankerRuntime) EnsureLoaded() bool {
	if r.IsReady() {
		return true
	}
	if !isONNXRerankerInstalled() {
		return false
	}
	if err := r.Load(); err != nil {
		log.Printf("[ONNX-Reranker] Lazy load failed: %v", err)
		return false
	}
	return true
}

func (t *unigramTokenizer) EncodePair(query, doc string, maxTokens int) []int64 {
	if maxTokens <= 0 {
		maxTokens = onnxRerankerMaxTokens
	}
	if maxTokens < 16 {
		maxTokens = 16
	}
	qPieces := t.segmentUnigram(normalizeTokenizerText(query, t.addPrefixSpace, t.replacement))
	dPieces := t.segmentUnigram(normalizeTokenizerText(doc, t.addPrefixSpace, t.replacement))

	// XLM-RoBERTa pair format: <s> query </s> </s> doc </s> (4 special tokens)
	budget := maxTokens - 4
	maxQuery := budget / 3
	if maxQuery < 64 {
		maxQuery = 64
	}
	if maxQuery > budget {
		maxQuery = budget
	}
	if len(qPieces) > maxQuery {
		qPieces = qPieces[:maxQuery]
	}
	maxDoc := budget - len(qPieces)
	if maxDoc < 0 {
		maxDoc = 0
	}
	if len(dPieces) > maxDoc {
		dPieces = dPieces[:maxDoc]
	}

	out := make([]int64, 0, len(qPieces)+len(dPieces)+4)
	out = append(out, int64(t.bosID))
	for _, p := range qPieces {
		out = append(out, int64(p.ID))
	}
	out = append(out, int64(t.eosID), int64(t.eosID))
	for _, p := range dPieces {
		out = append(out, int64(p.ID))
	}
	out = append(out, int64(t.eosID))
	return out
}

func sigmoidFloat64(x float64) float64 {
	if x >= 0 {
		z := math.Exp(-x)
		return 1.0 / (1.0 + z)
	}
	z := math.Exp(x)
	return z / (1.0 + z)
}

func (r *onnxRerankerRuntime) ScoreBatch(query string, docs []string) ([]float64, []float64, error) {
	if len(docs) == 0 {
		return nil, nil, nil
	}
	if !r.EnsureLoaded() {
		return nil, nil, fmt.Errorf("onnx reranker unavailable")
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.ready || r.session == nil || r.tokenizer == nil {
		return nil, nil, fmt.Errorf("onnx reranker unavailable")
	}

	batchSize := len(docs)
	encoded := make([][]int64, batchSize)
	maxLen := 0
	for i, doc := range docs {
		ids := r.tokenizer.EncodePair(query, doc, r.maxTokens)
		encoded[i] = ids
		if len(ids) > maxLen {
			maxLen = len(ids)
		}
	}
	if maxLen == 0 {
		return nil, nil, fmt.Errorf("tokenizer produced empty sequences")
	}

	padID := int64(r.tokenizer.padID)
	inputIDs := make([]int64, batchSize*maxLen)
	attentionMask := make([]int64, batchSize*maxLen)
	for i, ids := range encoded {
		row := i * maxLen
		for j := 0; j < maxLen; j++ {
			if j < len(ids) {
				inputIDs[row+j] = ids[j]
				attentionMask[row+j] = 1
			} else {
				inputIDs[row+j] = padID
				attentionMask[row+j] = 0
			}
		}
	}

	shape := ort.NewShape(int64(batchSize), int64(maxLen))
	inputIDsTensor, err := ort.NewTensor(shape, inputIDs)
	if err != nil {
		return nil, nil, err
	}
	defer inputIDsTensor.Destroy()

	maskTensor, err := ort.NewTensor(shape, attentionMask)
	if err != nil {
		return nil, nil, err
	}
	defer maskTensor.Destroy()

	outputs := []ort.Value{nil}
	if err := r.session.Run([]ort.Value{inputIDsTensor, maskTensor}, outputs); err != nil {
		return nil, nil, err
	}
	if outputs[0] == nil {
		return nil, nil, fmt.Errorf("reranker returned no logits output")
	}
	defer outputs[0].Destroy()

	outTensor, ok := outputs[0].(*ort.Tensor[float32])
	if !ok {
		return nil, nil, fmt.Errorf("reranker returned unexpected output tensor type")
	}
	data := outTensor.GetData()
	if len(data) < batchSize {
		return nil, nil, fmt.Errorf("reranker logits shorter than batch size (%d < %d)", len(data), batchSize)
	}

	logits := make([]float64, batchSize)
	probs := make([]float64, batchSize)
	stride := len(data) / batchSize
	for i := 0; i < batchSize; i++ {
		val := float64(data[i*stride])
		logits[i] = val
		probs[i] = sigmoidFloat64(val)
	}
	return logits, probs, nil
}

func (r *onnxRerankerRuntime) Choose(query string, criteria map[string]string, _ string) (jevReply, bool) {
	if strings.TrimSpace(query) == "" || len(criteria) == 0 {
		return jevReply{}, false
	}
	if !r.EnsureLoaded() {
		return jevReply{}, false
	}

	_, hasNone := criteria["none"]
	keys := make([]string, 0, len(criteria))
	for k := range criteria {
		if hasNone && k == "none" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		return jevReply{Selected: "none", Probabilities: map[string]float64{"none": 1.0}}, true
	}

	docs := make([]string, len(keys))
	for i, k := range keys {
		docs[i] = criteria[k]
	}
	logits, sigmoids, err := r.ScoreBatch(query, docs)
	if err != nil || len(logits) != len(keys) {
		return jevReply{}, false
	}

	probs := make(map[string]float64, len(criteria))
	if hasNone {
		bestKey := ""
		bestProb := -1.0
		for i, k := range keys {
			probs[k] = sigmoids[i]
			if sigmoids[i] > bestProb {
				bestProb = sigmoids[i]
				bestKey = k
			}
		}
		noneProb := 1.0 - bestProb
		if noneProb < 0 {
			noneProb = 0
		}
		probs["none"] = noneProb
		selected := bestKey
		if bestProb < onnxRerankerMemoryRelevanceThreshold {
			selected = "none"
		}
		return jevReply{Selected: selected, Probabilities: probs}, true
	}

	// Multi-class choice (e.g. turn gate): softmax over raw cross-encoder logits.
	maxLogit := logits[0]
	for _, l := range logits[1:] {
		if l > maxLogit {
			maxLogit = l
		}
	}
	sumExp := 0.0
	exps := make([]float64, len(logits))
	for i, l := range logits {
		e := math.Exp(l - maxLogit)
		exps[i] = e
		sumExp += e
	}
	bestKey := keys[0]
	bestProb := -1.0
	for i, k := range keys {
		p := exps[i] / sumExp
		probs[k] = p
		if p > bestProb {
			bestProb = p
			bestKey = k
		}
	}
	return jevReply{Selected: bestKey, Probabilities: probs}, true
}

func (r *onnxRerankerRuntime) ChooseWithScores(query string, criteria map[string]string) (string, map[string]float64, error) {
	reply, ok := r.Choose(query, criteria, "")
	if !ok {
		return "", nil, fmt.Errorf("onnx reranker unavailable")
	}
	return reply.Selected, reply.Probabilities, nil
}

func getONNXRerankerStatus() ManagedModelStatus {
	installed := isONNXRerankerInstalled()
	onnxReranker.mu.Lock()
	ready := onnxReranker.ready && onnxReranker.session != nil
	msg := onnxReranker.message
	onnxReranker.mu.Unlock()

	status := "missing"
	active := false
	if installed && ready {
		status = "ready"
		active = true
	} else if installed {
		status = "installed"
		if msg == "" || strings.Contains(msg, "not installed") {
			msg = "Model files are installed and will load automatically on use."
		}
	} else {
		msg = "Not installed. Download to use cross-encoder reranking & JEV decisions on Windows/Linux/macOS."
	}

	return ManagedModelStatus{
		Key:         onnxRerankerModelKey,
		Kind:        "reranker",
		DisplayName: "Jina Reranker v2 Multilingual (ONNX)",
		Provider:    "local",
		ModelID:     onnxRerankerModelID,
		Backend:     "onnx-cross-encoder",
		Installed:   installed,
		Active:      active,
		Status:      status,
		Message:     msg,
		InstallDir:  getONNXRerankerInstallDir(),
		DownloadURL: onnxRerankerModelURL,
		CanDownload: true,
	}
}
