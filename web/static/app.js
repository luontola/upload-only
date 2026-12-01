import htmx from "./vendor/htmx.esm.js";
import {initUploadForm} from "./upload.js";

// "Copy upload ID" buttons. htmx replaces the list, so listen on the document.
document.addEventListener("click", async event => {
    const button = event.target.closest("button[data-copy]");
    if (!button) {
        return;
    }
    const label = button.dataset.label ??= button.textContent;
    try {
        await navigator.clipboard.writeText(button.dataset.copy);
        button.textContent = "Copied";
    } catch {
        button.textContent = "Cannot copy";
    }
    setTimeout(() => button.textContent = label, 2000);
});

const uploadForm = document.getElementById("upload-form");
if (uploadForm) {
    initUploadForm(uploadForm);
}

document.documentElement.dataset.appReady = "true";

export {htmx};
