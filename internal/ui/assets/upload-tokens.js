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
