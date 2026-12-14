import htmx from "./vendor/htmx.esm.js";
import {initUploadPage} from "./upload.js";

// "Copy upload ID" buttons. htmx replaces the list, so listen on the document.
document.addEventListener("click", async event => {
    const button = event.target.closest("button[data-copy]");
    if (!button) {
        return;
    }
    // The status is next to the button, so that the button does not change its size.
    // role="status": screen readers read the new text.
    const status = button.parentElement.querySelector(".copy-status");
    try {
        await navigator.clipboard.writeText(button.dataset.copy);
        status.textContent = "Copied to clipboard";
        status.classList.remove("error");
    } catch {
        status.textContent = "Cannot copy. Select the text, and copy it.";
        status.classList.add("error");
    }
    clearTimeout(copyTimers.get(status));
    copyTimers.set(status, setTimeout(() => status.textContent = "", 2000));
});

const copyTimers = new WeakMap();

const uploadSets = document.getElementById("upload-sets");
if (uploadSets) {
    initUploadPage(uploadSets);
}

document.documentElement.dataset.appReady = "true";

export {htmx};
