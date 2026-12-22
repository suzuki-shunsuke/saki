// saki serve adds this script to the end of an HTML document shown in the panel. See showFrame
// in index.html, which handles the messages.
(() => {
  const scrollPrefix = "saki:scroll:";

  const send = (saki, value) => {
    if (window.parent !== window) {
      window.parent.postMessage({ saki, value }, "*");
    }
  };

  // The document changed: reload it. The scroll position is kept in window.name, which stays
  // over the reload; the sandbox has no storage, and the browser goes back to the fragment of
  // the URL instead of the scroll position.
  window.addEventListener("message", (e) => {
    if (e.source !== window.parent || e.data !== "saki:reload") {
      return;
    }
    window.name = `${scrollPrefix}${window.scrollX},${window.scrollY}`;
    location.reload();
  });

  window.addEventListener("load", () => {
    if (window.name.startsWith(scrollPrefix)) {
      const [x, y] = window.name.slice(scrollPrefix.length).split(",").map(Number);
      window.name = "";
      window.scrollTo({ left: x, top: y, behavior: "instant" });
    }
    send("ready");
  });

  let selected = false;
  document.addEventListener("selectionchange", () => {
    const sel = document.getSelection();
    const now = sel !== null && !sel.isCollapsed;
    if (now !== selected) {
      selected = now;
      send("selected", now);
    }
  });

  // The listeners are on the window, so that the document's own listeners come first and can
  // prevent the default.
  window.addEventListener("keydown", (e) => {
    if (e.key !== "Escape" || e.defaultPrevented || e.isComposing) {
      return;
    }
    const t = e.target;
    if (t instanceof HTMLElement && (t.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(t.tagName))) {
      return;
    }
    send("escape");
  });

  // A web link opens in a new tab, as many sites can't be shown in an iframe. A link in the
  // document moves without adding a history entry, so that going back leaves for the task shown
  // before. Other links, such as relative ones, do nothing.
  window.addEventListener("click", (e) => {
    const a = e.target instanceof Element ? e.target.closest("a[href], area[href]") : null;
    if (a === null || e.defaultPrevented) {
      return;
    }
    const href = a.getAttribute("href").trim();
    if (/^(https?:|mailto:)/i.test(href)) {
      a.setAttribute("target", "_blank");
      a.setAttribute("rel", "noopener noreferrer");
      return;
    }
    e.preventDefault();
    if (href.startsWith("#")) {
      location.replace(href);
    }
  });
})();
