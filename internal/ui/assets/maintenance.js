const dialog = document.querySelector('#cleanup-dialog');
const stage = dialog.querySelector('#cleanup-stage');
const initialStage = dialog.querySelector('#cleanup-scan-stage');
const opener = document.querySelector('#open-cleanup');
const close = dialog.querySelector('.maintenance-close');
const progress = dialog.querySelector('#cleanup-progress');
const collator = new Intl.Collator(undefined, { sensitivity: 'base' });
let busy = false;

function focusHeading() {
  stage.querySelector('[data-cleanup-focus]')?.focus();
}

function resetStage() {
  stage.replaceChildren(initialStage.content.cloneNode(true));
}

opener.addEventListener('click', () => {
  resetStage();
  dialog.showModal();
  focusHeading();
});
dialog.addEventListener('cancel', (event) => {
  if (busy) event.preventDefault();
});
stage.addEventListener('click', (event) => {
  if (busy) return;
  if (event.target.closest('[data-cleanup-close]')) dialog.close();
  if (event.target.closest('[data-cleanup-back]')) {
    resetStage();
    focusHeading();
  }
});

stage.addEventListener('change', (event) => {
  if (event.target.matches('input[name="item"]')) {
    const count = stage.querySelectorAll('input[name="item"]:checked').length;
    stage.querySelector('[data-selection-count]').textContent = `${count} selected`;
    const submit = stage.querySelector('[data-cleanup-submit]');
    submit.disabled = count === 0 || submit.dataset.scanRequired === 'true';
  }
  if (event.target.matches('input[name="lost-files"]')) {
    stage.querySelector('[data-cleanup-submit]').disabled = !event.target.checked;
  }
  if (!event.target.matches('[data-cleanup-sort]')) return;
  const order = event.target.value;
  for (const list of stage.querySelectorAll('[data-sort-items]')) {
    const items = [...list.children];
    items.sort((a, b) => {
      const originalOrder = Number(a.querySelector('input').value) - Number(b.querySelector('input').value);
      if (order === 'newest') return originalOrder;
      if (order === 'oldest') {
        if (!a.dataset.date || !b.dataset.date) {
          return Number(!a.dataset.date) - Number(!b.dataset.date) || originalOrder;
        }
        return Number(a.dataset.date) - Number(b.dataset.date) || originalOrder;
      }
      const byName = collator.compare(a.dataset.name, b.dataset.name);
      return (order === 'za' ? -byName : byName) || originalOrder;
    });
    list.append(...items);
  }
});

stage.addEventListener('submit', async (event) => {
  const form = event.target;
  if (!form.matches('[data-cleanup-form]')) return;
  event.preventDefault();
  if (busy) return;

  const scanning = form.dataset.cleanupForm === 'scan';
  const body = new URLSearchParams(new FormData(form));
  const submit = form.querySelector('[data-cleanup-submit]');
  const label = submit.textContent;
  const error = form.querySelector('[data-cleanup-error]');
  const controls = [...form.querySelectorAll('button:enabled, select:enabled, input:enabled:not([type="hidden"])'), close];
  error.hidden = true;
  busy = true;
  for (const control of controls) control.disabled = true;
  submit.textContent = scanning ? 'Scanning…' : 'Cleaning up…';
  progress.textContent = submit.textContent;
  let replaced = false;
  let needsScan = false;
  try {
    const response = await fetch(form.action, { method: 'POST', body, redirect: 'error' });
    if (!response.ok) {
      needsScan = !scanning && response.status !== 400;
      error.textContent = response.status === 401 ? 'Your session ended. Sign in and scan again.' : await response.text();
      error.hidden = false;
    } else {
      stage.innerHTML = await response.text();
      replaced = true;
    }
  } catch {
    needsScan = !scanning;
    error.textContent = scanning ? 'Couldn’t load the scan. Try again.' : 'Couldn’t confirm the outcome. Go back and scan again before trying cleanup.';
    error.hidden = false;
  } finally {
    busy = false;
    progress.textContent = '';
    for (const control of controls) control.disabled = false;
    submit.textContent = label;
    if (replaced) {
      focusHeading();
    } else if (needsScan) {
      submit.dataset.scanRequired = 'true';
      submit.disabled = true;
      stage.querySelector('[data-cleanup-back]').focus();
    } else {
      submit.focus();
    }
  }
});

opener.hidden = false;
