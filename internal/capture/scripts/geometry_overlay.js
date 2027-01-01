function (e = this) {
  const s = getComputedStyle(e), root = e === document.scrollingElement;
  const width = root ? innerWidth : e.offsetWidth - parseFloat(s.borderLeftWidth) - parseFloat(s.borderRightWidth);
  const height = root ? innerHeight : e.offsetHeight - parseFloat(s.borderTopWidth) - parseFloat(s.borderBottomWidth);
  // Hiding an occupying scrollbar would move content. Only hide an overlay
  // when the viewport and scroll extent both remain identical.
  if (width - e.clientWidth >= 1 || height - e.clientHeight >= 1 || s.scrollbarWidth === 'none') return () => true;
  const dims = () => [e.clientWidth, e.clientHeight, e.scrollWidth, e.scrollHeight];
  const before = dims(), prop = 'scrollbar-width', hadStyle = e.hasAttribute('style');
  const original = e.style.getPropertyValue(prop), priority = e.style.getPropertyPriority(prop);
  const restore = () => {
    if (e.style.getPropertyValue(prop) !== 'none' || e.style.getPropertyPriority(prop) !== 'important') return false;
    if (original) e.style.setProperty(prop, original, priority);
    else e.style.removeProperty(prop);
    if (!hadStyle && !e.getAttribute('style')) e.removeAttribute('style');
    return e.style.getPropertyValue(prop) === original && e.style.getPropertyPriority(prop) === priority;
  };
  e.style.setProperty(prop, 'none', 'important');
  if (dims().some((v, i) => v !== before[i])) {
    const restored = restore();
    return () => restored;
  }
  return restore;
}
