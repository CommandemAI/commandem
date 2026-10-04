// A narrow guide starts with the procedure, not an entire screen of TOC links.
// All content and anchors remain available without JavaScript.
document.addEventListener('DOMContentLoaded', () => {
  if (window.matchMedia('(max-width:850px)').matches) {
    for (const toc of document.querySelectorAll('.toc details')) toc.open = false;
  }
});
