// A narrow guide starts with the procedure, not an entire screen of TOC links.
// All content and anchors remain available without JavaScript.
function initHeadingLinks() {
  for (const heading of document.querySelectorAll('main .prose h2[id], main .prose h3[id]')) {
    if (heading.querySelector('.heading-permalink')) continue;
    const title = heading.textContent.trim();
    const link = document.createElement('a');
    link.className = 'heading-permalink';
    link.href = '#' + heading.id;
    link.textContent = '#';
    link.setAttribute('aria-label', 'Link to ' + title);
    heading.setAttribute('aria-label', title);
    heading.appendChild(link);
  }
}
document.addEventListener('DOMContentLoaded', () => {
  initHeadingLinks();
  if (window.matchMedia('(max-width:850px)').matches) {
    for (const toc of document.querySelectorAll('.toc details')) toc.open = false;
  }
});
