// saki serve adds this script to the end of an HTML document shown in the panel. See showFrame
// in index.html, which handles the messages.
(() => {
  const scrollPrefix = "saki:scroll:";

  const send = (saki, value) => {
    if (window.parent !== window) {
      window.parent.postMessage({ saki, value }, "*");
    }
  };

  // The document may take long to load, such as for an image of a slow site.
  send("started");

  // scrolled returns the scroll positions of the window and of the elements scrolled in the
  // document. An element is told by the indexes of its ancestors and itself among their
  // siblings, which a change of the document may shift: the positions are then a best effort.
  const scrolled = () => {
    const elements = [];
    for (const el of document.querySelectorAll("*")) {
      if (el.scrollLeft === 0 && el.scrollTop === 0) {
        continue;
      }
      const path = [];
      for (let e = el; e.parentElement !== null; e = e.parentElement) {
        path.unshift([...e.parentElement.children].indexOf(e));
      }
      elements.push({ path, left: el.scrollLeft, top: el.scrollTop });
    }
    return { left: window.scrollX, top: window.scrollY, elements };
  };

  const restore = (positions) => {
    for (const { path, left, top } of positions.elements) {
      const el = path.reduce((e, i) => e?.children[i], document.documentElement);
      el?.scrollTo({ left, top, behavior: "instant" });
    }
    window.scrollTo({ left: positions.left, top: positions.top, behavior: "instant" });
  };

  // The document changed: reload it. The scroll positions are kept in window.name, which stays
  // over the reload; the sandbox has no storage, and the browser goes back to the fragment of
  // the URL instead of the scroll position.
  window.addEventListener("message", (e) => {
    if (e.source !== window.parent || e.data !== "saki:reload") {
      return;
    }
    window.name = scrollPrefix + JSON.stringify(scrolled());
    location.reload();
  });

  window.addEventListener("load", () => {
    if (window.name.startsWith(scrollPrefix)) {
      const positions = JSON.parse(window.name.slice(scrollPrefix.length));
      window.name = "";
      restore(positions);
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

  // linkOf returns the link clicked and its destination, or null. A link in SVG may have its
  // destination in xlink:href.
  const linkOf = (e) => {
    const link = e.target instanceof Element ? e.target.closest("a, area") : null;
    const href = link?.getAttribute("href") ?? link?.getAttributeNS("http://www.w3.org/1999/xlink", "href") ?? null;
    return href === null ? null : { link, href: href.trim() };
  };

  const isWeb = (href) => /^(https?:|mailto:)/i.test(href);

  // A web link opens in a new tab, as many sites can't be shown in an iframe. A link in the
  // document moves without adding a history entry, so that going back leaves for the task shown
  // before. Other links, such as relative ones, do nothing.
  window.addEventListener("click", (e) => {
    const clicked = linkOf(e);
    if (clicked === null || e.defaultPrevented) {
      return;
    }
    const { link, href } = clicked;
    if (isWeb(href)) {
      if (link instanceof SVGElement) {
        e.preventDefault();
        window.open(href, "_blank", "noopener,noreferrer");
        return;
      }
      link.setAttribute("target", "_blank");
      link.setAttribute("rel", "noopener noreferrer");
      return;
    }
    e.preventDefault();
    if (href.startsWith("#")) {
      // The URL is given whole, because <base> would change what the fragment is relative to.
      location.replace(location.href.split("#")[0] + href);
    }
  });

  // The middle button opens a link in a new tab, which only web links are for.
  window.addEventListener("auxclick", (e) => {
    const clicked = linkOf(e);
    if (e.button === 1 && clicked !== null && !isWeb(clicked.href)) {
      e.preventDefault();
    }
  });
})();
