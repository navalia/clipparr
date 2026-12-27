// Close toolbar menus on an outside click or Escape, and drop posters that are not there yet.
document.addEventListener("click", (event) => {
  for (const menu of document.querySelectorAll("details.menu[open]")) {
    if (!menu.contains(event.target)) menu.open = false;
  }
});

document.addEventListener("keydown", (event) => {
  if (event.key !== "Escape") return;
  for (const menu of document.querySelectorAll("details.menu[open]")) {
    menu.open = false;
    menu.querySelector("summary").focus();
  }
});

for (const image of document.querySelectorAll(".poster img")) {
  if (image.complete && image.naturalWidth === 0) image.remove();
  image.addEventListener("error", () => image.remove());
}

// Opening a dialog focuses its first button, the close one: give the focus to the dialog
// itself instead. A button marked autofocus keeps it.
const openModal = (dialog) => {
  dialog.showModal();
  if (!document.activeElement?.matches(".close")) return;
  dialog.tabIndex = -1;
  dialog.focus();
};

// Dialogs arrive through htmx: open them as modals, which traps focus and closes on Escape.
document.addEventListener("htmx:load", (event) => {
  const root = event.detail.elt;
  const dialog = root.matches("dialog[data-modal]") ? root : root.querySelector("dialog[data-modal]");
  if (dialog && !dialog.open) openModal(dialog);
  const video = dialog?.querySelector("video");
  if (!video) return;
  video.addEventListener("error", () => {
    video.hidden = true;
    dialog.querySelector(".alert").hidden = false;
  });
  // A closed dialog stays in the page: without this the video would play on.
  dialog.addEventListener("close", () => dialog.remove());
});

// A badge proposing another spelling of the artist writes it in the field.
document.addEventListener("click", (event) => {
  const badge = event.target.closest("[data-set-artist]");
  if (!badge) return;
  const field = badge.closest("form").elements.artist;
  field.value = badge.dataset.setArtist;
  field.dispatchEvent(new Event("input", { bubbles: true }));
  field.focus();
});

// Buttons that close their dialog from inside another form.
document.addEventListener("click", (event) => {
  event.target.closest("[data-close]")?.closest("dialog").close();
});

// Enter in a dialog field must not reload the page.
document.addEventListener("submit", (event) => {
  if (event.target.id === "add-form") event.preventDefault();
});

// htmx swaps nothing when a request fails: say so instead of waiting forever.
const failures = {
  "htmx:sendError": () => "Clipparr did not answer. Check that it is running, then reload the page.",
  "htmx:responseError": (detail) =>
    `Clipparr could not do that (error ${detail.xhr.status}). Reload the page and try again; see System → Logs.`,
};
for (const [name, message] of Object.entries(failures)) {
  document.addEventListener(name, (event) => {
    const host = event.detail.elt.closest("dialog") || document.querySelector(".page");
    if (host.querySelector("[data-failure]")) return; // Polling would repeat it every second.
    const alert = document.createElement("p");
    alert.dataset.failure = "";
    alert.className = "alert";
    alert.setAttribute("role", "alert");
    alert.textContent = message(event.detail);
    host.prepend(alert);
  });
}

// Search results: list or grid, remembered by this browser.
const showLayout = (layout) => {
  document.body.classList.toggle("results-grid", layout === "grid");
  for (const button of document.querySelectorAll("[data-layout]")) {
    button.setAttribute("aria-pressed", String(button.dataset.layout === layout));
  }
};
document.addEventListener("click", (event) => {
  const chosen = event.target.closest("[data-layout]")?.dataset.layout;
  if (!chosen) return;
  localStorage.setItem("clipparr.results", chosen);
  showLayout(chosen);
});
// The buttons arrive with the results.
document.addEventListener("htmx:load", () => showLayout(localStorage.getItem("clipparr.results") || "list"));

// While a slow request runs, show where it stands.
document.addEventListener("htmx:beforeRequest", (event) => {
  const source = event.detail.elt;
  const address = source.dataset.progress;
  if (!address) return;
  const line = source.closest(".loading, .more").querySelector("[data-progress-text]");
  const timer = setInterval(async () => {
    if (!source.isConnected || !source.classList.contains("htmx-request")) return clearInterval(timer);
    // A missed update is not worth an error: the request itself reports its own.
    const response = await fetch(address).catch(() => null);
    const text = response?.ok ? await response.text() : "";
    if (text) line.textContent = text;
  }, 500);
});

// Phone: the sidebar is a drawer.
const toggle = document.querySelector(".drawer-toggle");
if (toggle) {
  const set = (open) => {
    document.body.classList.toggle("drawer-open", open);
    toggle.setAttribute("aria-expanded", String(open));
  };
  toggle.addEventListener("click", () => set(!document.body.classList.contains("drawer-open")));
  document.querySelector(".backdrop").addEventListener("click", () => set(false));
  document.addEventListener("keydown", (event) => {
    if (event.key !== "Escape" || !document.body.classList.contains("drawer-open")) return;
    set(false);
    toggle.focus();
  });
}

// Settings: advanced options are hidden until asked for, and Save waits for a change.
const advanced = document.getElementById("toggle-advanced");
if (advanced) {
  const show = (on) => {
    document.body.classList.toggle("show-advanced", on);
    advanced.setAttribute("aria-pressed", String(on));
    advanced.querySelector("span").textContent = on ? "Hide Advanced" : "Show Advanced";
  };
  show(localStorage.getItem("clipparr.advanced") === "yes");
  advanced.addEventListener("click", () => {
    const on = !document.body.classList.contains("show-advanced");
    localStorage.setItem("clipparr.advanced", on ? "yes" : "no");
    show(on);
  });
}

const settings = document.getElementById("settings-form");
const save = document.getElementById("save-settings");
if (settings && save) {
  const values = () => new URLSearchParams(new FormData(settings)).toString();
  const initial = values();
  const refresh = () => {
    const changed = settings.hasAttribute("data-dirty") || values() !== initial;
    save.disabled = !changed;
    save.querySelector("span").textContent = changed ? "Save Changes" : "No Changes";
  };
  settings.addEventListener("input", refresh);
  settings.addEventListener("change", refresh);
  // An invalid field that is hidden could not be shown to the user.
  settings.addEventListener("invalid", () => document.body.classList.add("show-advanced"), true);
  refresh();
}

// Add New: the dialog opens at once with placeholders, and the answer replaces them.
const addDialog = document.getElementById("add-dialog");
if (addDialog) {
  const content = document.getElementById("add-content");
  const loading = document.getElementById("add-loading");
  const open = () => {
    content.replaceChildren(loading.content.cloneNode(true));
    if (!addDialog.open) openModal(addDialog);
  };
  // Removing the content also stops the preview, which would play on behind a closed dialog.
  addDialog.addEventListener("close", () => content.replaceChildren());
  document.addEventListener("click", (event) => {
    if (event.target.closest("[data-open-add]")) open();
  });
  // A pasted link opens it without a click.
  if (document.querySelector("[data-open-add][data-auto]")) open();
  for (const name of ["htmx:responseError", "htmx:sendError"]) {
    document.addEventListener(name, (event) => {
      if (!event.detail.elt.matches("[data-open-add]")) return;
      const failed = document.createElement("div");
      failed.className = "modal-body";
      failed.innerHTML = '<p class="alert" role="alert"></p>';
      failed.firstChild.textContent = failures[name](event.detail);
      content.querySelector(".modal-body")?.replaceWith(failed);
      content.querySelector("h2").textContent = "Add video";
    });
  }
}

// Switching between Music video and Concert searches again at once.
const addSearch = document.querySelector(".add-search");
if (addSearch) {
  addSearch.addEventListener("change", (event) => {
    const query = addSearch.elements.q.value.trim();
    // A link does not depend on the type: sending it again would only reopen the dialog.
    if (event.target.name === "kind" && query && !/youtu\.?be/i.test(query)) addSearch.requestSubmit();
  });
}
