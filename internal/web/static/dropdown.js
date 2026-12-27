// Dropdowns drawn by the app: every <select>, and each <input data-options="datalist-id">,
// which suggests values and still takes any other. The native select stays in the form,
// hidden, so that values are sent and events fire as before.
(() => {
  let count = 0;

  const plain = (text) => text.normalize("NFD").replace(/\p{Diacritic}/gu, "").toLowerCase();

  // dropdown gives face, a button or an input, a list of choices under it.
  // choices() returns [{value, label, chosen}], pick(value) applies one.
  const dropdown = (wrapper, face, choices, pick) => {
    const list = document.createElement("ul");
    list.id = `dropdown-${++count}`;
    list.className = "dropdown-list";
    list.setAttribute("role", "listbox");
    list.hidden = true;
    wrapper.append(list);
    face.setAttribute("role", "combobox");
    face.setAttribute("aria-controls", list.id);
    face.setAttribute("aria-expanded", "false");
    let active = -1;

    const activate = (index) => {
      active = index;
      [...list.children].forEach((item, at) => item.classList.toggle("active", at === index));
      const item = list.children[index];
      if (!item) return face.removeAttribute("aria-activedescendant");
      face.setAttribute("aria-activedescendant", item.id);
      item.scrollIntoView({ block: "nearest" });
    };
    const close = () => {
      list.hidden = true;
      face.setAttribute("aria-expanded", "false");
      activate(-1);
    };
    const open = (filter = "") => {
      const shown = choices().filter((choice) => plain(choice.label).includes(plain(filter)));
      list.replaceChildren(...shown.map((choice, at) => {
        const item = document.createElement("li");
        item.id = `${list.id}-${at}`;
        item.setAttribute("role", "option");
        item.setAttribute("aria-selected", String(choice.chosen));
        item.dataset.value = choice.value;
        item.textContent = choice.label;
        return item;
      }));
      if (!shown.length) return close();
      list.hidden = false;
      face.setAttribute("aria-expanded", "true");
      activate(shown.findIndex((choice) => choice.chosen));
    };
    const choose = (item) => {
      close();
      pick(item.dataset.value);
    };

    // The focus stays on the face while the list is used.
    list.addEventListener("mousedown", (event) => event.preventDefault());
    list.addEventListener("click", (event) => {
      // Inside a <label> the click would otherwise go on to the face and reopen the list.
      event.preventDefault();
      const item = event.target.closest("li");
      if (item) choose(item);
    });
    face.addEventListener("click", () => {
      face.focus(); // Safari does not focus a clicked button.
      if (list.hidden) open(); else close();
    });
    face.addEventListener("blur", close);
    face.addEventListener("keydown", (event) => {
      const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
      if (step) {
        event.preventDefault();
        if (list.hidden) return open();
        activate((active + step + list.children.length) % list.children.length);
      } else if (list.hidden) {
        return;
      } else if (event.key === "Escape") {
        event.preventDefault(); // The dialog around it stays open.
        event.stopPropagation();
        close();
      } else if (event.key === "Enter" || (event.key === " " && face.tagName === "BUTTON")) {
        event.preventDefault();
        if (list.children[active]) choose(list.children[active]); else close();
      }
    });
    return { open, close };
  };

  const announce = (field) => {
    for (const type of ["input", "change"]) field.dispatchEvent(new Event(type, { bubbles: true }));
  };

  const wrap = (field) => {
    const wrapper = document.createElement("div");
    wrapper.className = "dropdown";
    field.before(wrapper);
    return wrapper;
  };

  const fromSelect = (select) => {
    const wrapper = wrap(select);
    const face = document.createElement("button");
    face.type = "button";
    face.className = "dropdown-face";
    // The face comes first: a surrounding <label> then names and opens it.
    wrapper.append(face, select);
    select.hidden = true;
    if (select.id) {
      face.id = `${select.id}-face`;
      const label = document.querySelector(`label[for="${select.id}"]`);
      if (label) label.htmlFor = face.id;
    }
    const show = () => { face.textContent = select.selectedOptions[0]?.label ?? ""; };
    show();
    select.addEventListener("change", show);
    dropdown(wrapper, face,
      () => [...select.options].map((option) => ({ value: option.value, label: option.label, chosen: option.selected })),
      (value) => {
        if (value === select.value) return;
        select.value = value;
        announce(select);
      });
  };

  const fromInput = (input) => {
    // The page may draw the box itself, to put something beside the input.
    let wrapper = input.closest(".dropdown");
    if (!wrapper) {
      wrapper = wrap(input);
      wrapper.classList.add("editable");
      wrapper.append(input);
    }
    const source = document.getElementById(input.dataset.options);
    input.setAttribute("aria-autocomplete", "list");
    const menu = dropdown(wrapper, input,
      () => [...source.options].map((option) => ({ value: option.value, label: option.value, chosen: option.value === input.value })),
      (value) => {
        input.value = value;
        announce(input);
      });
    // Only typing filters the list: the event sent after a choice must not reopen it.
    input.addEventListener("input", (event) => {
      if (event.isTrusted) menu.open(input.value);
    });
  };

  const enhance = (root) => {
    for (const field of root.querySelectorAll("select, input[data-options]")) {
      if (field.dataset.enhanced) continue;
      field.dataset.enhanced = "true";
      if (field.tagName === "SELECT") fromSelect(field); else fromInput(field);
    }
  };
  enhance(document);
  document.addEventListener("htmx:load", (event) => enhance(event.detail.elt));
})();
