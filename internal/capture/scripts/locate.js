(path, roots) => {
  // A configured CSS selector must identify one node across this document
  // and its open roots. Explicit path steps stay inside the selected host.
  if (!roots) {
    roots = [document];
    for (const root of roots) {
      for (const node of root.querySelectorAll('*')) {
        if (node.shadowRoot) roots.push(node.shadowRoot);
      }
    }
  }
  let found;
  for (const step of path.split(' >> css=')) {
    found = null;
    for (const root of roots) {
      const matches = root.querySelectorAll(step);
      if (matches.length > 1 || (found && matches.length)) return null;
      if (matches.length) found = matches[0];
    }
    if (!found) return null;
    roots = found.shadowRoot ? [found.shadowRoot] : [];
  }
  return found;
}
