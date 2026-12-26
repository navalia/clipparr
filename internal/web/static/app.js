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
