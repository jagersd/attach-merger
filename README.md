# Merge PDFs & Images from email attachments

This repository is largely AI generated and created to fullfill a specific need a of a local non-profit organization. It combines a good number of readily available libraries and is not meant to be directly re-used. But if you want to, feel free to do so. 

Features:
- Image -> PDF conversion (A4 width)
- PDF merging (pdfcpu)
- EML parsing (extracts attachments)
- Assets (HTML/JS/CSS) embedded with go:embed for a single binary

Build
1. Fetch modules and build:
   ```
   go build -o merger
   ```

Run
```
./merger
```
Open http://localhost:8080

Notes & adjustments
- Uploaded session data is stored in a temp directory (os.MkdirTemp). A cleanup is scheduled for 30 minutes after upload. You can adjust or change cleanup behavior.
- Maximum upload size is limited in the server (200 MiB). Adjust in main.go if needed.
- The merged PDF filename is `merged.pdf` on download. You can tweak Content-Disposition and naming as desired.

