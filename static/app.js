(() => {
  const dropArea = document.getElementById("drop-area");
  const fileElem = document.getElementById("fileElem");
  const fileListEl = document.getElementById("file-list");
  const mergeBtn = document.getElementById("mergeBtn");
  const clearBtn = document.getElementById("clearBtn");
  const status = document.getElementById("status");
  const result = document.getElementById("result");
  const downloadLink = document.getElementById("download-link");

  let files = [];

  function preventDefaults(e) {
    e.preventDefault();
    e.stopPropagation();
  }

  ["dragenter", "dragover", "dragleave", "drop"].forEach(evt => {
    dropArea.addEventListener(evt, preventDefaults, false);
  });

  ["dragenter", "dragover"].forEach(evt => {
    dropArea.addEventListener(evt, () => dropArea.classList.add("highlight"), false);
  });

  ["dragleave", "drop"].forEach(evt => {
    dropArea.addEventListener(evt, () => dropArea.classList.remove("highlight"), false);
  });

  dropArea.addEventListener("drop", handleDrop, false);
  dropArea.addEventListener("click", () => fileElem.click(), false);
  fileElem.addEventListener("change", (e) => addFiles(e.target.files), false);

  mergeBtn.addEventListener("click", uploadAll);
  clearBtn.addEventListener("click", clearAll);

  function handleDrop(e) {
    const dt = e.dataTransfer;
    const newFiles = dt.files;
    addFiles(newFiles);
  }

  function addFiles(list) {
    const arr = [...list];
    let added = 0;
    arr.forEach(f => {
      if (!files.some(x => x.file.name === f.name && x.file.size === f.size)) {
        files.push({ file: f, id: genId() });
        added++;
      }
    });
    if (added > 0) {
      renderFileList();
    }
    fileElem.value = "";
  }

  function renderFileList() {
    fileListEl.innerHTML = "";
    if (files.length === 0) {
      fileListEl.innerHTML = '<div class="muted">Wacht op bestanden.</div>';
      mergeBtn.disabled = true;
      clearBtn.disabled = true;
      return;
    }
    files.forEach(item => {
      const row = document.createElement("div");
      row.className = "file-row";
      const name = document.createElement("div");
      name.className = "file-name";
      name.textContent = item.file.name + " (" + formatBytes(item.file.size) + ")";
      const actions = document.createElement("div");
      actions.className = "file-actions";
      const removeBtn = document.createElement("button");
      removeBtn.className = "btn btn-small btn-danger";
      removeBtn.textContent = "Remove";
      removeBtn.addEventListener("click", () => {
        files = files.filter(f => f.id !== item.id);
        renderFileList();
      });
      actions.appendChild(removeBtn);
      row.appendChild(name);
      row.appendChild(actions);
      fileListEl.appendChild(row);
    });
    mergeBtn.disabled = false;
    clearBtn.disabled = false;
  }

  function uploadAll() {
    if (files.length === 0) return;
    mergeBtn.disabled = true;
    clearBtn.disabled = true;
    status.textContent = "Uploading and merging...";
    result.style.display = "none";

    const form = new FormData();
    files.forEach(item => form.append("files[]", item.file, item.file.name));

    fetch("/upload", {
      method: "POST",
      body: form
    })
    .then(resp => {
      if (!resp.ok) throw new Error("Upload gefaald: " + resp.statusText);
      return resp.json();
    })
    .then(data => {
      status.textContent = "Samenvoeging gereed.";
      result.style.display = "block";
      downloadLink.href = data.url;
      downloadLink.textContent = "Download merged PDF";
      // keep the merged result available; allow clearing or new uploads
      files = [];
      renderFileList();
    })
    .catch(err => {
      status.textContent = String(err);
      mergeBtn.disabled = false;
      clearBtn.disabled = false;
    });
  }

  function clearAll() {
    files = [];
    renderFileList();
    status.textContent = "";
    result.style.display = "none";
  }

  // helpers
  function genId() {
    return Math.random().toString(36).slice(2, 9);
  }
  function formatBytes(bytes, decimals = 1) {
    if (bytes === 0) return "0 B";
    const k = 1024;
    const dm = decimals < 0 ? 0 : decimals;
    const sizes = ["B", "KB", "MB", "GB", "TB"];
    const i = Math.floor(Math.log(bytes) / Math.log(k));
    return parseFloat((bytes / Math.pow(k, i)).toFixed(dm)) + " " + sizes[i];
  }

  // initial render
  renderFileList();
})();
