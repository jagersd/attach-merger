package main

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/grafana/gofpdf"
	"github.com/jhillyerd/enmime"
	"github.com/pdfcpu/pdfcpu/pkg/api"
)

//go:embed templates/* static/*
var content embed.FS

var tmpl *template.Template

func init() {
	var err error
	tmpl, err = template.ParseFS(content, "templates/index.html")
	if err != nil {
		log.Fatalf("failed to parse templates: %v", err)
	}
}

func main() {
	http.HandleFunc("/", indexHandler)

	// Serve static files from the embedded "static" directory at /static/
	staticFS, err := fs.Sub(content, "static")
	if err != nil {
		log.Fatalf("failed to create sub filesystem for static: %v", err)
	}
	http.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticFS))))

	http.HandleFunc("/upload", uploadHandler)
	http.HandleFunc("/download/", downloadHandler)

	addr := ":8080"
	log.Printf("listening on %s ...", addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}

func indexHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.Execute(w, nil); err != nil {
		log.Printf("template execute error: %v", err)
	}
}

func uploadHandler(w http.ResponseWriter, r *http.Request) {
	// limit reasonable upload size, e.g. 200MB
	r.Body = http.MaxBytesReader(w, r.Body, 200<<20)

	if err := r.ParseMultipartForm(200 << 20); err != nil {
		http.Error(w, "failed to parse multipart form: "+err.Error(), http.StatusBadRequest)
		return
	}

	// create a session temp dir
	sessionID, err := randomID(12)
	if err != nil {
		http.Error(w, "failed to create session id", http.StatusInternalServerError)
		return
	}
	sessionDir, err := os.MkdirTemp("", "merge-"+sessionID+"-")
	if err != nil {
		http.Error(w, "failed to create temp dir: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// cleanup goroutine after 30 minutes
	go func(d string) {
		time.Sleep(30 * time.Minute)
		os.RemoveAll(d)
	}(sessionDir)

	files := r.MultipartForm.File["files[]"]
	if files == nil {
		if f := r.MultipartForm.File["file"]; f != nil {
			files = f
		}
	}
	if len(files) == 0 {
		http.Error(w, "no files uploaded", http.StatusBadRequest)
		return
	}

	var savedPaths []string
	for _, fh := range files {
		in, err := fh.Open()
		if err != nil {
			http.Error(w, "failed to open uploaded file: "+err.Error(), http.StatusInternalServerError)
			return
		}

		name := filepath.Base(fh.Filename)
		if name == "" {
			exts, _ := mime.ExtensionsByType(fh.Header.Get("Content-Type"))
			ext := ".bin"
			if len(exts) > 0 {
				ext = exts[0]
			}
			name = "upload" + ext
		}
		dst := filepath.Join(sessionDir, name)
		out, err := os.Create(dst)
		if err != nil {
			in.Close()
			http.Error(w, "failed to create file: "+err.Error(), http.StatusInternalServerError)
			return
		}
		_, err = io.Copy(out, in)
		in.Close()
		out.Close()
		if err != nil {
			http.Error(w, "failed to write file: "+err.Error(), http.StatusInternalServerError)
			return
		}
		savedPaths = append(savedPaths, dst)
	}

	// If any saved file is .eml, extract attachments into sessionDir
	for _, p := range savedPaths {
		if strings.EqualFold(filepath.Ext(p), ".eml") {
			if err := extractAttachmentsFromEML(p, sessionDir); err != nil {
				log.Printf("warning: failed to extract attachments from %s: %v", p, err)
			}
			// Optionally remove the .eml file itself (keep it if you want)
			os.Remove(p)
		}
	}

	// Now merge PDFs and images from sessionDir
	outPath := filepath.Join(sessionDir, "out.pdf")
	if err := mergePDFsAndImages(sessionDir, outPath); err != nil {
		http.Error(w, "failed to merge files: "+err.Error(), http.StatusInternalServerError)
		return
	}

	downloadURL := "/download/" + sessionID + "/out.pdf"
	resp := map[string]string{"url": downloadURL}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func downloadHandler(w http.ResponseWriter, r *http.Request) {
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/download/"), "/", 2)
	if len(parts) != 2 {
		http.NotFound(w, r)
		return
	}
	sessionID := parts[0]
	fileName := parts[1]

	sessionGlob := filepath.Join(os.TempDir(), "merge-"+sessionID+"-*")
	matches, _ := filepath.Glob(sessionGlob)
	if len(matches) == 0 {
		http.NotFound(w, r)
		return
	}
	sessionDir := matches[0]
	target := filepath.Join(sessionDir, filepath.Clean("/"+fileName))

	if !strings.HasPrefix(target, sessionDir) {
		http.NotFound(w, r)
		return
	}
	stat, err := os.Stat(target)
	if err != nil || stat.IsDir() {
		http.NotFound(w, r)
		return
	}

	f, err := os.Open(target)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()

	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", "attachment; filename=\"merged.pdf\"")
	http.ServeContent(w, r, "merged.pdf", stat.ModTime(), f)

	// Optionally remove the sessionDir after download:
	// os.RemoveAll(sessionDir)
}

func randomID(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func mergePDFsAndImages(inputDir, outputFile string) error {
	entries, err := os.ReadDir(inputDir)
	if err != nil {
		return err
	}

	var pdfFiles []string
	var tempPDFs []string

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		fullPath := filepath.Join(inputDir, entry.Name())
		switch ext {
		case ".pdf":
			pdfFiles = append(pdfFiles, fullPath)
		case ".jpg", ".jpeg", ".png":
			tempPDF, err := imageToPDF(fullPath, ext)
			if err != nil {
				return fmt.Errorf("failed to convert %s: %w", entry.Name(), err)
			}
			pdfFiles = append(pdfFiles, tempPDF)
			tempPDFs = append(tempPDFs, tempPDF)
		}
	}

	if len(pdfFiles) == 0 {
		return fmt.Errorf("no PDF or image files found in %s", inputDir)
	}

	if err := api.MergeCreateFile(pdfFiles, outputFile, false, nil); err != nil {
		return err
	}

	for _, f := range tempPDFs {
		os.Remove(f)
	}

	return nil
}

func imageToPDF(imagePath, ext string) (string, error) {
	pdf := gofpdf.New("P", "mm", "A4", "")
	pdf.AddPage()
	imageType := ""
	switch ext {
	case ".jpg", ".jpeg":
		imageType = "JPG"
	case ".png":
		imageType = "PNG"
	default:
		return "", fmt.Errorf("unsupported image type: %s", ext)
	}
	opt := gofpdf.ImageOptions{ImageType: imageType, ReadDpi: true}
	// leave margins 10mm, fit width to 190mm
	pdf.ImageOptions(imagePath, 10, 10, 190, 0, false, opt, 0, "")
	tempPDF := imagePath + ".pdf"
	if err := pdf.OutputFileAndClose(tempPDF); err != nil {
		return "", err
	}
	return tempPDF, nil
}

func extractAttachmentsFromEML(emlPath, inDir string) error {
	f, err := os.Open(emlPath)
	if err != nil {
		return err
	}
	defer f.Close()

	env, err := enmime.ReadEnvelope(f)
	if err != nil {
		return err
	}

	for _, att := range env.Attachments {
		outPath := filepath.Join(inDir, att.FileName)
		if _, err := os.Stat(outPath); err == nil {
			ext := filepath.Ext(outPath)
			base := strings.TrimSuffix(filepath.Base(outPath), ext)
			outPath = filepath.Join(inDir, base+"_"+randomSuffix()+ext)
		}
		outFile, err := os.Create(outPath)
		if err != nil {
			return err
		}
		_, err = outFile.Write(att.Content)
		outFile.Close()
		if err != nil {
			return fmt.Errorf("failed to write attachment %s: %w", att.FileName, err)
		}
	}
	return nil
}

func randomSuffix() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
