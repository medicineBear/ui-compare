(() => {
  // Only called for an inherited about:blank without src or srcdoc.
  const d = document;
  return d.URL === 'about:blank' && d.readyState === 'complete' &&
    !!d.head && !!d.body && d.documentElement.childElementCount === 2 &&
    !d.body.childElementCount && !d.body.textContent.trim() && !d.head.childElementCount &&
    !d.body.attributes.length && !d.head.attributes.length && !d.documentElement.attributes.length &&
    !d.adoptedStyleSheets?.length && !d.body.shadowRoot;
})()
