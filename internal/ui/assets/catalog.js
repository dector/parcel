const catalogActions = document.querySelector('.catalog-actions');

if (catalogActions) {
  document.addEventListener('click', (event) => {
    if (catalogActions.open && !catalogActions.contains(event.target)) {
      catalogActions.open = false;
    }
  });

  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && catalogActions.open) {
      catalogActions.open = false;
      catalogActions.querySelector('summary').focus();
    }
  });
}
