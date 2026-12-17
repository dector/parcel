const filter = document.querySelector('.upload-token-filter-panel');
if (filter) {
  const [all, ...projects] = filter.querySelectorAll('input[name="app"]');
  const hasUncheckedProjects = () => projects.some((project) => !project.checked);

  all.indeterminate = hasUncheckedProjects() && projects.some((project) => project.checked);

  filter.addEventListener('change', (event) => {
    if (event.target === all) {
      // When there are no project rows, All can still toggle global tokens.
      if (projects.length) all.checked = hasUncheckedProjects();
      all.indeterminate = false;
      for (const project of projects) project.checked = all.checked;
    } else {
      all.checked = !hasUncheckedProjects();
      all.indeterminate = !all.checked && projects.some((project) => project.checked);
    }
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
