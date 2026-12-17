const filter = document.querySelector('.upload-token-filter-panel');
if (filter) {
  const all = filter.querySelector('input[value=""]');
  const projects = [...filter.querySelectorAll('input[name="app"]')].filter((input) => input !== all);

  filter.addEventListener('change', (event) => {
    if (event.target === all && all.checked) {
      for (const project of projects) project.checked = false;
    }
    all.checked = !projects.some((project) => project.checked);
  });
}

for (const link of document.querySelectorAll('a[data-revoke-dialog]')) {
  const dialog = document.getElementById(link.dataset.revokeDialog);
  if (typeof dialog?.showModal !== 'function') continue;

  link.setAttribute('aria-haspopup', 'dialog');
  link.addEventListener('click', (event) => {
    if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;

    dialog.showModal();
    event.preventDefault();
  });
}
