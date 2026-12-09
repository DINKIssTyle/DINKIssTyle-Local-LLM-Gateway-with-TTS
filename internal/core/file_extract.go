package core

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
)

const (
	maxFileExtractBytes   = 20 << 20 // 20 MB
	maxExtractedTextRunes = 120000
)

type fileExtractResponse struct {
	Name      string `json:"name"`
	Size      int    `json:"size"`
	Kind      string `json:"kind"`
	Pages     int    `json:"pages,omitempty"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated,omitempty"`
}

func handleFileExtract() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxFileExtractBytes+(1<<20))
		if err := r.ParseMultipartForm(maxFileExtractBytes); err != nil {
			http.Error(w, "File too large or invalid multipart form (max 20MB): "+err.Error(), http.StatusBadRequest)
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "Missing file field", http.StatusBadRequest)
			return
		}
		defer file.Close()

		data, err := io.ReadAll(io.LimitReader(file, maxFileExtractBytes+1))
		if err != nil {
			http.Error(w, "Failed to read file: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if len(data) == 0 {
			http.Error(w, "Uploaded file is empty", http.StatusBadRequest)
			return
		}
		if len(data) > maxFileExtractBytes {
			http.Error(w, "File exceeds 20MB limit", http.StatusRequestEntityTooLarge)
			return
		}

		name := "attachment"
		if header != nil && strings.TrimSpace(header.Filename) != "" {
			name = filepath.Base(header.Filename)
		}
		ext := strings.ToLower(filepath.Ext(name))

		var (
			text  string
			pages int
			kind  string
		)

		switch ext {
		case ".pdf":
			kind = "pdf"
			text, pages, err = extractPDFText(data)
			if err != nil {
				http.Error(w, "Failed to extract PDF text: "+err.Error(), http.StatusUnprocessableEntity)
				return
			}
		case ".docx":
			kind = "docx"
			text, err = extractDOCXText(data)
			if err != nil {
				http.Error(w, "Failed to extract DOCX text: "+err.Error(), http.StatusUnprocessableEntity)
				return
			}
		default:
			if !utf8.Valid(data) {
				http.Error(w, "Unsupported binary file format", http.StatusUnsupportedMediaType)
				return
			}
			kind = "text"
			text = string(data)
		}

		text = strings.TrimSpace(text)
		truncated := false
		if utf8.RuneCountInString(text) > maxExtractedTextRunes {
			runes := []rune(text)
			text = string(runes[:maxExtractedTextRunes])
			truncated = true
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(fileExtractResponse{
			Name:      name,
			Size:      len(data),
			Kind:      kind,
			Pages:     pages,
			Text:      text,
			Truncated: truncated,
		})
	}
}

func extractPDFText(data []byte) (text string, pages int, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("PDF parser panic: %v", r)
		}
	}()
	reader, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", 0, err
	}
	numPages := reader.NumPage()
	if numPages <= 0 {
		return "", 0, nil
	}
	var sb strings.Builder
	for i := 1; i <= numPages; i++ {
		page := reader.Page(i)
		if page.V.IsNull() {
			continue
		}
		pageText, pageErr := page.GetPlainText(nil)
		if pageErr != nil {
			continue
		}
		cleaned := strings.TrimSpace(pageText)
		if cleaned == "" {
			continue
		}
		if sb.Len() > 0 {
			sb.WriteString("\n\n")
		}
		if numPages > 1 {
			fmt.Fprintf(&sb, "--- Page %d ---\n", i)
		}
		sb.WriteString(cleaned)
	}
	return sb.String(), numPages, nil
}

func extractDOCXText(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", err
	}
	var docFile *zip.File
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			docFile = f
			break
		}
	}
	if docFile == nil {
		return "", fmt.Errorf("word/document.xml not found in docx")
	}
	rc, err := docFile.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()

	dec := xml.NewDecoder(io.LimitReader(rc, maxFileExtractBytes))
	var sb strings.Builder
	inText := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "t":
				inText = true
			case "tab":
				sb.WriteByte('\t')
			case "br", "cr":
				sb.WriteByte('\n')
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				if sb.Len() > 0 && !strings.HasSuffix(sb.String(), "\n") {
					sb.WriteByte('\n')
				}
			}
		case xml.CharData:
			if inText {
				sb.Write(t)
			}
		}
	}
	return strings.TrimSpace(sb.String()), nil
}
