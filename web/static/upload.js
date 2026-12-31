// The upload page: one card for each upload set, adding files, the upload of the files
// in chunks, and the progress. The API is in web/api.go.
//
// The server renders the saved state of the sets (web/pages.templ). When the saved state
// changes (a set is made, files are added, a file is complete or cancelled, a set closes),
// a card asks the server for a new copy of itself, and htmx morphs it into the page.
// This code renders only the state of the uploads in this browser tab, and the values that
// change many times a second. It writes only to elements that have the hx-morph-skip
// attribute, so that a refresh does not reset them.

import htmx from "./vendor/htmx.esm.js";

const TUS_VERSION = "1.0.0";
const MAX_PARALLEL = 2;
const FIRST_RETRY_DELAY = 1000;
const MAX_RETRY_DELAY = 30_000;
// A chunk upload that makes no progress for this long is stopped and tried again.
const STALL_TIMEOUT = 120_000;
const SPEED_WINDOW = 10_000;
const RENDER_INTERVAL = 1000;
// A card is refreshed from the server at most this often.
const REFRESH_INTERVAL = 1000;

const STATUS_TEXT = {
    pending: "Ready",
    waiting: "Add this file again to continue the upload.",
    queued: "Waiting",
    uploading: "Uploading",
    retrying: "Connection problem. Trying again…",
    complete: "Complete",
    cancelling: "Cancelling…",
};

const CLOSED_TEXT = "This upload set is closed. To upload these files, use “Upload another set of files”.";

class Entry {
    constructor({file = null, name, size, lastModified}) {
        this.file = file;
        this.name = name;
        this.size = size;
        this.lastModified = lastModified;
        // pending, waiting, queued, uploading, retrying, complete, failed, cancelling or cancelled
        this.status = "pending";
        /** @type {Card} */
        this.card = null;
        this.set = null;
        this.id = null;
        this.offset = 0;
        this.inFlight = 0;
        this.md5 = "";
        this.error = "";
        this.cancelled = false;
        this.xhr = null;
        this.samples = [];
        // the file card of a file that the server does not render yet
        this.li = null;
        // true while the request that adds the file to a set is in progress
        this.sending = false;
    }

    static fromFile(file) {
        return new Entry({file, name: file.name, size: file.size, lastModified: file.lastModified});
    }

    get loaded() {
        return Math.min(this.size, this.offset + this.inFlight);
    }

    get active() {
        return ["queued", "uploading", "retrying", "cancelling"].includes(this.status);
    }
}

let state;
let pendingFileCount = 0;
/** @type {Card[]} */
const cards = [];
const cardsByElement = new WeakMap();

export function initUploadPage(container) {
    state = JSON.parse(document.getElementById("upload-state").textContent);
    container.querySelectorAll(".upload-set").forEach(element => new Card(element));

    const cardOf = target => cardsByElement.get(target.closest(".upload-set"));

    container.addEventListener("change", event => {
        const input = event.target;
        if (input.matches("input[type=file]")) {
            cardOf(input)?.addFiles([...input.files]);
            input.value = "";
        }
    });
    container.addEventListener("submit", event => {
        event.preventDefault();
        void cardOf(event.target)?.upload();
    });
    container.addEventListener("click", event => {
        if (event.target.closest("button.upload-button[type=button]")) {
            void cardOf(event.target)?.upload();
            return;
        }
        const button = event.target.closest("button.cancel");
        if (button) {
            const card = cardOf(button);
            const entry = card?.entryFor(button.closest(".file"));
            if (entry) {
                void card.cancel(entry);
            }
        }
    });
    container.addEventListener("dragover", event => {
        const zone = event.target.closest(".drop-zone");
        if (zone) {
            event.preventDefault();
            zone.classList.add("dragover");
        }
    });
    container.addEventListener("dragleave", event => event.target.closest(".drop-zone")?.classList.remove("dragover"));
    container.addEventListener("drop", event => {
        const zone = event.target.closest(".drop-zone");
        if (zone) {
            event.preventDefault();
            zone.classList.remove("dragover");
            const card = cardOf(zone);
            card?.addFiles(droppedFiles(event.dataTransfer, card));
        }
    });
    // A file that is dropped outside a drop zone must not open in the browser.
    window.addEventListener("dragover", event => event.preventDefault());
    window.addEventListener("drop", event => event.preventDefault());

    const addSetButton = document.getElementById("add-set");
    addSetButton.addEventListener("click", () => void addSet(container, addSetButton));

    setInterval(() => {
        const now = Date.now();
        for (const card of cards) {
            if (card.entries.some(e => e.active)) {
                card.render(now);
            }
        }
    }, RENDER_INTERVAL);

    setInterval(() => {
        for (const card of cards) {
            card.checkClosed();
        }
    }, 1000);

    window.addEventListener("beforeunload", event => {
        if (allEntries().some(e => e.active)) {
            event.preventDefault();
            event.returnValue = "";
        }
    });
}

// "Upload another set of files": the server renders the new card.
async function addSet(container, button) {
    const message = document.getElementById("add-set-message");
    const number = container.querySelectorAll(".upload-set").length + 1;
    button.disabled = true;
    message.hidden = true;
    try {
        const res = await fetch(`/${encodeURIComponent(state.page)}/new-set?number=${number}`);
        if (!res.ok) {
            throw new Error(`status ${res.status}`);
        }
        const row = button.parentElement;
        await htmx.swap({sourceElement: row, target: row, swap: "beforebegin", text: await res.text()});
        const element = row.previousElementSibling;
        new Card(element);
        element.scrollIntoView({block: "nearest"});
        element.querySelector("input:not([type=file]), textarea")?.focus({preventScroll: true});
    } catch {
        message.textContent = "Cannot connect to the server. Check your network connection, and try again.";
        message.hidden = false;
    } finally {
        button.disabled = false;
    }
}

function droppedFiles(dataTransfer, card) {
    const files = [];
    let folders = 0;
    for (const item of dataTransfer.items) {
        if (item.kind !== "file") {
            continue;
        }
        if (item.webkitGetAsEntry?.()?.isDirectory) {
            folders++;
            continue;
        }
        const file = item.getAsFile();
        if (file) {
            files.push(file);
        }
    }
    if (folders > 0) {
        card.showMessage("Folders cannot be uploaded. Open the folder, and select the files in it.", true);
    }
    return files;
}

function describe(file) {
    return {name: file.name, size: file.size, lastModified: file.lastModified};
}

function allEntries() {
    return cards.flatMap(card => card.entries);
}

// The card of one upload set. A new card has a form; after the set is made, the server
// renders the card.
class Card {
    constructor(element) {
        this.element = element;
        /** @type {Entry[]} */
        this.entries = [];
        // The set, or null when the user is filling in the form for a new set.
        this.set = null;
        this.creating = false;
        this.adding = false;
        // the ids of the files that were cancelled in this tab
        this.cancelledIds = new Set();
        this.totalSamples = [];
        this.refresh = {running: false, wanted: false, last: 0, timer: null, delay: FIRST_RETRY_DELAY};
        cards.push(this);
        cardsByElement.set(element, this);
        this.syncFromServer();
        this.updateControls();
        this.render(Date.now());
    }

    // syncFromServer reads the set's state that the server put in the card.
    syncFromServer() {
        const json = this.element.dataset.set;
        if (!json) {
            this.markClosed();
            return;
        }
        const data = JSON.parse(json);
        this.set ??= {uploadId: data.uploadId, chunkSize: data.chunkSize, form: data.form, closed: false};
        this.set.closesAt = Date.now() + data.closesInMs;
        for (const f of data.files) {
            let entry = this.entries.find(e => e.id === f.id);
            if (f.status === "cancelled" || this.cancelledIds.has(f.id)) {
                if (entry && !entry.active) {
                    this.remove(entry);
                }
                continue;
            }
            if (!entry) {
                // After a page reload, the user must add the file again to continue the upload.
                entry = new Entry(f);
                entry.card = this;
                entry.set = this.set;
                entry.id = f.id;
                entry.offset = f.offset;
                entry.status = f.status === "complete" ? "complete" : "waiting";
                this.entries.push(entry);
            } else if (f.status === "complete" && entry.status !== "complete") {
                entry.status = "complete";
                entry.offset = entry.size;
            }
        }
    }

    entryFor(li) {
        if (!li) {
            return null;
        }
        if (li.dataset.fileId) {
            return this.entries.find(e => e.id === Number(li.dataset.fileId));
        }
        return this.entries.find(e => e.li === li);
    }

    // Adding files. The files wait until the user clicks "Start uploading".

    addFiles(files) {
        if (files.length === 0) {
            return;
        }
        this.clearMessage();
        if (this.set?.closed) {
            this.showMessage(CLOSED_TEXT, true);
            return;
        }
        const template = document.getElementById("file-card-template");
        const list = this.element.querySelector(".files.pending");
        for (const file of files) {
            const entry = Entry.fromFile(file);
            entry.card = this;
            entry.li = template.content.firstElementChild.cloneNode(true);
            // With an id, a refresh does not morph the card into the card of another file.
            entry.li.id = `pending-file-${++pendingFileCount}`;
            entry.li.querySelector(".file-name").textContent = file.name;
            list.append(entry.li);
            this.entries.push(entry);
        }
        this.updateControls();
        this.render(Date.now());
        // The next step is to click "Start uploading". (A disabled button cannot get the focus.)
        this.element.querySelector(".upload-button")?.focus();
    }

    // "Start uploading": makes the set, or adds the files to the set.
    async upload() {
        if (this.creating || this.adding) {
            return;
        }
        const pending = this.entries.filter(e => e.status === "pending");
        if (pending.length === 0) {
            return;
        }
        if (this.set === null) {
            await this.createSet(pending);
        } else {
            await this.addToSet(pending);
        }
    }

    async createSet(pending) {
        const form = this.element.querySelector(".set-form");
        if (!form.reportValidity()) {
            return;
        }
        const values = formValues(form);
        this.creating = true;
        pending.forEach(e => e.sending = true);
        this.clearMessage();
        this.updateControls();
        this.render(Date.now());
        const res = await request("POST", "/api/sets",
            {page: state.page, form: values, files: pending.map(e => describe(e.file))});
        this.creating = false;
        pending.forEach(e => e.sending = false);
        if (!res?.ok) {
            this.showMessage(errorMessage(res), true);
            this.updateControls();
            this.render(Date.now());
            return;
        }
        this.set = {uploadId: res.body.uploadId, chunkSize: res.body.chunkSize, form: values, closed: false};
        res.body.files.forEach((f, i) => {
            const entry = pending[i];
            entry.set = this.set;
            entry.id = f.id;
            start(entry, f);
        });
        this.touch();
        this.requestRefresh();
        this.updateControls();
        pump();
    }

    async addToSet(pending) {
        const set = this.set;
        if (set.closed) {
            this.showMessage(CLOSED_TEXT, true);
            return;
        }
        this.adding = true;
        pending.forEach(e => e.sending = true);
        this.clearMessage();
        this.updateControls();
        this.render(Date.now());
        const res = await request("POST", `/api/sets/${encodeURIComponent(set.uploadId)}/files`,
            {form: set.form, files: pending.map(e => describe(e.file))});
        this.adding = false;
        pending.forEach(e => e.sending = false);
        if (res?.status === 409 && res.body?.error === "closed") {
            this.markClosed();
            this.updateControls();
            this.render(Date.now());
            this.requestRefresh();
            return;
        }
        if (!res?.ok) {
            this.showMessage(errorMessage(res), true);
            this.updateControls();
            this.render(Date.now());
            return;
        }
        res.body.files.forEach((f, i) => {
            const entry = pending[i];
            // A file that the user added again after a page reload continues the earlier upload.
            const waiting = this.entries.find(e => e.id === f.id && e.status === "waiting");
            if (waiting) {
                waiting.file = entry.file;
                this.remove(entry);
                start(waiting, f);
            } else {
                entry.set = set;
                entry.id = f.id;
                start(entry, f);
            }
        });
        this.touch();
        this.requestRefresh();
        this.updateControls();
        pump();
    }

    // Removing and cancelling

    async cancel(entry) {
        if (entry.status === "pending") {
            this.remove(entry);
            this.updateControls();
            return;
        }
        entry.cancelled = true;
        entry.status = "cancelling";
        entry.xhr?.abort();
        this.render(Date.now());
        // The server can still be receiving the aborted chunk ("busy"), so try a few times.
        for (let i = 0; i < 20; i++) {
            const res = await request("DELETE", fileUrl(entry), undefined, {"Tus-Resumable": TUS_VERSION});
            if (res?.ok || res?.status === 404) {
                break;
            }
            if (res?.body?.error === "complete") {
                entry.cancelled = false;
                complete(entry, entry.md5);
                return;
            }
            await sleep(500);
        }
        entry.status = "cancelled";
        this.cancelledIds.add(entry.id);
        this.remove(entry);
        this.touch();
        this.requestRefresh();
        this.updateControls();
        pump();
    }

    remove(entry) {
        const i = this.entries.indexOf(entry);
        if (i >= 0) {
            this.entries.splice(i, 1);
        }
        entry.li?.remove();
        entry.li = null;
    }

    // The set's lifetime

    // touch records activity in the set, like the server does, to know when the set closes.
    touch() {
        if (!this.set) {
            return;
        }
        const incomplete = this.entries.some(e => e.status !== "complete");
        this.set.closesAt = Date.now() + (incomplete ? state.incompleteTimeoutMs : state.openDurationMs);
    }

    checkClosed() {
        if (this.set && !this.set.closed && Date.now() >= this.set.closesAt) {
            this.markClosed();
            this.updateControls();
            this.render(Date.now());
            this.requestRefresh();
        }
    }

    markClosed() {
        if (!this.set || this.set.closed) {
            return;
        }
        this.set.closed = true;
        if (this.entries.some(e => e.status === "pending")) {
            this.showMessage(CLOSED_TEXT, true);
        }
    }

    // Refreshing from the server

    requestRefresh() {
        if (!this.set) {
            return;
        }
        const r = this.refresh;
        r.wanted = true;
        if (r.running || r.timer) {
            return;
        }
        const wait = Math.max(0, r.last + REFRESH_INTERVAL - Date.now());
        r.timer = setTimeout(() => {
            r.timer = null;
            void this.doRefresh();
        }, wait);
    }

    async doRefresh() {
        const r = this.refresh;
        r.running = true;
        r.wanted = false;
        r.last = Date.now();
        let ok = false;
        try {
            const res = await fetch(`/${encodeURIComponent(state.page)}/sets/${encodeURIComponent(this.set.uploadId)}`);
            if (res.ok) {
                await this.swap(await res.text());
                ok = true;
            } else if (res.status === 404) {
                ok = true; // the set is not this session's: nothing to show
            }
        } catch {
            // a network error: try again
        }
        r.running = false;
        if (!ok) {
            r.wanted = true;
            r.timer = setTimeout(() => {
                r.timer = null;
                void this.doRefresh();
            }, r.delay);
            r.delay = Math.min(r.delay * 2, MAX_RETRY_DELAY);
            return;
        }
        r.delay = FIRST_RETRY_DELAY;
        if (r.wanted) {
            this.requestRefresh();
        }
    }

    async swap(html) {
        const old = this.element;
        await htmx.swap({sourceElement: old, target: old, swap: "outerMorph", text: html});
        const element = document.getElementById(`set-${this.set.uploadId}`);
        if (element && element !== old) {
            // a new card was replaced by the card of its set
            this.element = element;
            cardsByElement.set(element, this);
        }
        // The file cards that upload.js made: when the server renders the file, remove the
        // card. Otherwise keep it in the list of pending files (the morph removes the cards
        // from a new card, when it becomes the card of the set).
        const pendingList = this.element.querySelector(".files.pending");
        for (const entry of this.entries) {
            if (!entry.li) {
                continue;
            }
            if (entry.id !== null && document.getElementById(`file-${this.set.uploadId}-${entry.id}`)) {
                entry.li.remove();
                entry.li = null;
            } else if (pendingList && entry.li.parentElement !== pendingList) {
                pendingList.append(entry.li);
            }
        }
        this.syncFromServer();
        this.updateControls();
        this.render(Date.now());
    }

    // Rendering

    updateControls() {
        const form = this.element.querySelector(".set-form");
        if (form) {
            // After the set is made, the server's card replaces the form.
            for (const field of form.elements) {
                if (field.name) {
                    field.disabled = this.creating || this.set !== null;
                }
            }
        }
        const pending = this.entries.some(e => e.status === "pending");
        const draftHeading = this.element.querySelector(".pending-files h3");
        if (draftHeading) {
            draftHeading.hidden = !pending;
        }
        const button = this.element.querySelector(".upload-button");
        if (button) {
            const closed = this.set?.closed ?? false;
            // Not disabled when the form is not filled: the browser's form validation then
            // shows which field is missing.
            button.disabled = this.creating || this.adding || closed || !pending;
            // The button is shown only when there are files to upload.
            button.parentElement.hidden = closed || !pending;
        }
        const dropZone = this.element.querySelector(".drop-zone");
        if (dropZone && this.set?.closed) {
            dropZone.hidden = true;
        }
    }

    render(now) {
        for (const entry of this.entries) {
            this.renderFile(entry, now);
        }
        this.renderTotal(now);
        this.renderBadge();
    }

    fileElement(entry) {
        if (entry.id !== null && this.set) {
            return document.getElementById(`file-${this.set.uploadId}-${entry.id}`) ?? entry.li;
        }
        return entry.li;
    }

    renderFile(entry, now) {
        const li = this.fileElement(entry);
        const status = li?.querySelector(".status[hx-morph-skip]");
        if (!status) {
            return; // the server renders the file (complete or cancelled)
        }
        const loaded = entry.loaded;
        const complete = entry.status === "complete";
        setText(status.querySelector(".status-text"), entry.status === "failed" ? entry.error : STATUS_TEXT[entry.status]);
        status.classList.toggle("error", entry.status === "failed");
        const button = status.querySelector(".cancel");
        setText(button, entry.status === "pending" ? "Remove" : "Cancel");
        button.hidden = complete || entry.status === "cancelling" || entry.sending;
        const speed = entry.status === "uploading" ? measureSpeed(entry.samples, loaded, now) : null;
        setText(li.querySelector(".rate[hx-morph-skip]"), rateText(speed, entry.size - loaded));
        setText(li.querySelector(".size[hx-morph-skip]"),
            entry.status === "pending" || complete ? formatBytes(entry.size) : formatBytesOf(loaded, entry.size));
        renderProgress(li.querySelector(".file-progress[hx-morph-skip]"), loaded, entry.size, complete);
    }

    renderTotal(now) {
        const status = this.set && document.getElementById(`ts-${this.set.uploadId}`);
        if (!status) {
            return; // no total, or the server renders it (complete)
        }
        const files = this.entries.filter(e => e.id !== null);
        const size = files.reduce((sum, e) => sum + e.size, 0);
        const loaded = files.reduce((sum, e) => sum + e.loaded, 0);
        const complete = files.every(e => e.status === "complete");
        const uploading = files.some(e => e.status === "uploading");
        const active = files.some(e => e.active);
        const speed = uploading ? measureSpeed(this.totalSamples, loaded, now) : null;
        if (!uploading) {
            this.totalSamples = [];
        }
        setText(status.querySelector(".status-text"), complete ? "Complete" : active ? "Uploading" : status.dataset.text);
        setText(document.getElementById(`tr-${this.set.uploadId}`), rateText(speed, size - loaded));
        setText(document.getElementById(`tz-${this.set.uploadId}`), complete ? formatBytes(size) : formatBytesOf(loaded, size));
        renderProgress(document.getElementById(`tp-${this.set.uploadId}`), loaded, size, complete);
    }

    renderBadge() {
        const badge = this.element.querySelector(".badge[hx-morph-skip]");
        if (!badge) {
            return;
        }
        const uploading = this.entries.some(e => e.active);
        const text = uploading ? "Uploading" : badge.dataset.text;
        const className = `badge ${uploading ? "uploading" : badge.dataset.class}`;
        setText(badge, text);
        if (badge.className !== className) {
            badge.className = className;
        }
    }

    // Messages

    showMessage(text, isError = false) {
        const message = this.element.querySelector(".set-message");
        message.textContent = text;
        message.classList.toggle("error", isError);
        message.hidden = false;
    }

    clearMessage() {
        const message = this.element.querySelector(".set-message");
        message.textContent = "";
        message.hidden = true;
    }
}

function formValues(form) {
    const values = {};
    for (const field of form.elements) {
        if (field.name) {
            values[field.name] = field.value;
        }
    }
    return values;
}

function setText(element, text) {
    if (element && element.textContent !== text) {
        element.textContent = text;
    }
}

function renderProgress(wrapper, loaded, size, complete) {
    if (!wrapper) {
        return;
    }
    const progress = wrapper.querySelector("progress");
    const max = Math.max(size, 1);
    const value = complete ? max : loaded;
    if (progress.max !== max) {
        progress.max = max;
    }
    if (progress.value !== value) {
        progress.value = value;
    }
    setText(wrapper.querySelector(".percent"), `${percent(loaded, size, complete)}%`);
}

function rateText(speed, bytesLeft) {
    if (speed === null) {
        return "";
    }
    const rate = `${formatBytes(Math.round(speed))}/s`;
    const timeLeft = speed > 0 ? formatDuration(bytesLeft / speed) : "";
    return timeLeft ? `${rate}, ${timeLeft} left` : rate;
}

// Uploading. The limit of parallel uploads is for the whole page.

function pump() {
    const entries = allEntries();
    while (entries.filter(e => e.status === "uploading" || e.status === "retrying").length < MAX_PARALLEL) {
        const next = entries.find(e => e.status === "queued");
        if (!next) {
            break;
        }
        next.status = "uploading";
        uploadFile(next).finally(() => {
            next.card.updateControls();
            next.card.render(Date.now());
            pump();
        });
    }
    for (const card of cards) {
        card.render(Date.now());
    }
}

async function uploadFile(entry) {
    let delay = FIRST_RETRY_DELAY;
    while (!entry.cancelled) {
        const res = await putChunk(entry).catch(() => null);
        if (entry.cancelled) {
            return;
        }
        if (res?.status === 204 && res.offset !== null) {
            delay = FIRST_RETRY_DELAY;
            entry.status = "uploading";
            entry.offset = res.offset;
            if (res.offset === entry.size) {
                complete(entry, res.md5);
                return;
            }
            entry.card.touch();
            continue;
        }
        if (res?.status === 409 && res.body?.error === "offset") {
            entry.offset = res.body.offset;
            continue;
        }
        if (res && res.status !== 200 && !retryable(res)) {
            fail(entry, res);
            return;
        }
        // A network error, a server error or an interrupted chunk: wait, and then ask
        // the server where to continue.
        entry.status = "retrying";
        entry.card.render(Date.now());
        await sleep(delay);
        delay = Math.min(delay * 2, MAX_RETRY_DELAY);
        if (entry.cancelled) {
            return;
        }
        const status = await headFile(entry);
        if (entry.cancelled) {
            return;
        }
        if (status?.ok && status.offset !== null) {
            entry.offset = status.offset;
            if (status.offset === entry.size) {
                complete(entry, status.md5);
                return;
            }
        } else if (status && !status.ok && !retryable(status)) {
            fail(entry, status);
            return;
        }
    }
}

function retryable(res) {
    return (res.status >= 500 && res.status !== 507)
        || res.status === 408 || res.status === 429
        || (res.status === 409 && res.body?.error === "busy")
        || (res.status === 400 && res.body?.error === "incomplete chunk");
}

// start queues the upload of a file that the server added to the set.
function start(entry, f) {
    entry.offset = f.offset;
    entry.status = f.complete ? "complete" : "queued";
}

function complete(entry, md5) {
    entry.status = "complete";
    entry.offset = entry.size;
    entry.md5 = md5;
    entry.card.touch();
    entry.card.requestRefresh();
    entry.card.render(Date.now());
}

function fail(entry, res) {
    entry.status = "failed";
    entry.error = errorMessage(res);
    if (res.status === 507) {
        entry.card.showMessage(entry.error, true);
    }
}

function putChunk(entry) {
    return new Promise((resolve, reject) => {
        const start = entry.offset;
        const end = Math.min(start + entry.set.chunkSize, entry.size);
        const xhr = new XMLHttpRequest();
        entry.xhr = xhr;
        let lastProgress = Date.now();
        const watchdog = setInterval(() => {
            if (Date.now() - lastProgress > STALL_TIMEOUT) {
                xhr.abort();
            }
        }, 5000);
        const done = () => {
            clearInterval(watchdog);
            entry.inFlight = 0;
            entry.xhr = null;
        };
        xhr.open("PATCH", fileUrl(entry));
        xhr.setRequestHeader("Tus-Resumable", TUS_VERSION);
        xhr.setRequestHeader("Content-Type", "application/offset+octet-stream");
        xhr.setRequestHeader("Upload-Offset", String(start));
        xhr.upload.addEventListener("progress", event => {
            lastProgress = Date.now();
            entry.inFlight = event.loaded;
        });
        xhr.addEventListener("load", () => {
            done();
            resolve({
                status: xhr.status,
                body: parseJSON(xhr.responseText),
                offset: parseOffset(xhr.getResponseHeader("Upload-Offset")),
                md5: xhr.getResponseHeader("Upload-MD5") ?? "",
            });
        });
        xhr.addEventListener("error", () => {
            done();
            reject(new Error("network error"));
        });
        xhr.addEventListener("abort", () => {
            done();
            reject(new Error("aborted"));
        });
        xhr.send(entry.file.slice(start, end));
    });
}

// headFile asks the server for the offset of the file (tus HEAD). The response has no body,
// so the error messages come from the status code.
async function headFile(entry) {
    let res;
    try {
        res = await fetch(fileUrl(entry), {method: "HEAD", headers: {"Tus-Resumable": TUS_VERSION}});
    } catch {
        return null; // a network error
    }
    return {
        ok: res.ok,
        status: res.status,
        body: res.ok ? null : {message: HEAD_ERRORS[res.status]},
        offset: parseOffset(res.headers.get("Upload-Offset")),
        md5: res.headers.get("Upload-MD5") ?? "",
    };
}

const HEAD_ERRORS = {
    404: "The upload set or file was not found.",
    410: "The upload of this file was cancelled.",
};

function parseOffset(value) {
    return value !== null && /^\d+$/.test(value) ? Number(value) : null;
}

function fileUrl(entry) {
    return `/api/sets/${encodeURIComponent(entry.set.uploadId)}/files/${entry.id}`;
}

// Helpers

async function request(method, url, body, headers = {}) {
    let res;
    try {
        res = await fetch(url, {
            method,
            headers: body ? {"Content-Type": "application/json", ...headers} : headers,
            body: body ? JSON.stringify(body) : undefined,
        });
    } catch {
        return null; // a network error
    }
    return {ok: res.ok, status: res.status, body: parseJSON(await res.text().catch(() => ""))};
}

function errorMessage(res) {
    if (!res) {
        return "Cannot connect to the server. Check your network connection, and try again.";
    }
    return res.body?.message ?? `The server returned the error ${res.status}.`;
}

function parseJSON(text) {
    try {
        return JSON.parse(text);
    } catch {
        return null;
    }
}

function sleep(ms) {
    return new Promise(resolve => setTimeout(resolve, ms));
}

// measureSpeed returns bytes per second over the last SPEED_WINDOW, or null if it is not known yet.
// The loaded bytes go down when a file is removed from the total (cancelled), or when a chunk is
// sent again. Then the measurement starts again, because the old samples would give a negative speed.
export function measureSpeed(samples, loaded, now) {
    if (samples.length > 0 && loaded < samples[samples.length - 1].loaded) {
        samples.length = 0;
    }
    samples.push({time: now, loaded});
    while (samples.length > 2 && samples[0].time < now - SPEED_WINDOW) {
        samples.shift();
    }
    const first = samples[0];
    const elapsed = now - first.time;
    if (elapsed < 1000) {
        return null;
    }
    return (loaded - first.loaded) * 1000 / elapsed;
}

function percent(part, total, complete) {
    if (complete || total === 0) {
        return complete ? 100 : 0;
    }
    return Math.floor(part * 100 / total);
}

// formatBytes shows a size in SI units, e.g. "1.5 GB". internal/bytesize has the same function.
export function formatBytes(n) {
    const [divisor, unit] = byteUnit(n);
    return `${formatIn(n, divisor)} ${unit}`;
}

// formatBytesOf shows a part of a size, both in the unit of the size, e.g. "2.5 / 4.0 GB".
// internal/bytesize has the same function.
export function formatBytesOf(part, size) {
    const [divisor, unit] = byteUnit(size);
    return `${formatIn(part, divisor)} / ${formatIn(size, divisor)} ${unit}`;
}

function byteUnit(n) {
    if (n < 1000) {
        return [1, "B"];
    }
    let f = n;
    let divisor = 1;
    for (const unit of ["kB", "MB", "GB", "TB"]) {
        f /= 1000;
        divisor *= 1000;
        if (f < 999.95 || unit === "TB") {
            return [divisor, unit];
        }
    }
}

function formatIn(n, divisor) {
    return divisor === 1 ? String(n) : (n / divisor).toFixed(1);
}

// formatDuration shows a time left, e.g. "4 min 30 s". Over 5 minutes, seconds are not shown.
export function formatDuration(seconds) {
    if (!isFinite(seconds) || seconds < 0) {
        return "";
    }
    const s = Math.ceil(seconds);
    if (s < 60) {
        return `${s} s`;
    }
    if (s <= 300) {
        return `${Math.floor(s / 60)} min ${s % 60} s`;
    }
    if (s < 3600) {
        return `${Math.floor(s / 60)} min`;
    }
    return `${Math.floor(s / 3600)} h ${Math.floor(s % 3600 / 60)} min`;
}
