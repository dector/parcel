import './datastar-1.0.5.js';

const filter = document.querySelector('.upload-token-filter-panel');
const dropdown = filter.closest('details');
const [all, ...projects] = filter.querySelectorAll('input[name="app"]');
const page = filter.elements.namedItem('page');
const hasUncheckedProjects = () => projects.some((project) => !project.checked);
const refresh = (number) => {
  page.value = number;
  filter.dispatchEvent(new Event('tokens-refresh'));
};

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
  refresh(1);
});

// The master checkbox is enough to represent All, even with many projects.
filter.addEventListener('formdata', ({ formData }) => {
  if (!all.checked) return;
  formData.set('app', '');
});

document.addEventListener('click', (event) => {
  if (dropdown.open && !dropdown.contains(event.target)) dropdown.open = false;

  if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;

  const pageLink = event.target.closest('a[data-token-page]');
  if (pageLink) {
    event.preventDefault();
    refresh(pageLink.dataset.tokenPage);
    return;
  }

  const revokeLink = event.target.closest('a[data-revoke-dialog]');
  if (!revokeLink) return;
  const dialog = document.getElementById(revokeLink.dataset.revokeDialog);
  if (typeof dialog?.showModal !== 'function') return;
  dialog.showModal();
  event.preventDefault();
});
