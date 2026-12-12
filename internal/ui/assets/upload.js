const uploadForm = document.querySelector('#apk-upload-form');

if (uploadForm && window.XMLHttpRequest && window.FormData) {
  const fileInput = uploadForm.querySelector('input[name="apk"]');
  const submitButton = uploadForm.querySelector('button[type="submit"]');
  const progress = document.querySelector('#apk-upload-progress');
  const status = document.querySelector('#apk-upload-status');
  const error = document.querySelector('#apk-upload-error');

  function showError(message) {
    fileInput.disabled = false;
    submitButton.disabled = false;
    progress.hidden = true;
    status.textContent = '';
    error.textContent = message;
  }

  uploadForm.addEventListener('submit', (event) => {
    event.preventDefault();
    if (submitButton.disabled) return;

    const file = fileInput.files[0];
    if (!file) {
      showError('Choose an APK file.');
      return;
    }
    if (file.size > 150_000_000) {
      showError('The APK exceeds the 150 MB (150,000,000 bytes) limit. Choose a smaller file.');
      return;
    }

    const data = new FormData(uploadForm);
    fileInput.disabled = true;
    submitButton.disabled = true;
    error.textContent = '';
    status.textContent = 'Uploading APK…';
    progress.removeAttribute('value');
    progress.hidden = false;

    const request = new XMLHttpRequest();
    request.upload.addEventListener('progress', (event) => {
      if (event.lengthComputable && event.total > 0) {
        progress.value = Math.floor(event.loaded * 100 / event.total);
      }
    });
    request.upload.addEventListener('load', () => {
      progress.value = 100;
      status.textContent = 'Upload sent. Preparing preview…';
    });
    request.addEventListener('load', () => {
      if (request.status !== 201) {
        const contentType = request.getResponseHeader('Content-Type') || '';
        const message = /^text\/plain(?:\s*;|$)/i.test(contentType) ? request.responseText.trim() : '';
        showError(message || `Upload failed (HTTP ${request.status}). Try again.`);
        return;
      }

      let destination;
      try {
        const { previewURL } = JSON.parse(request.responseText);
        if (typeof previewURL === 'string' && previewURL.trim()) {
          destination = new URL(previewURL, window.location.href);
        }
      } catch {
        // Missing or malformed preview response.
      }
      if (!destination || destination.origin !== window.location.origin || destination.protocol !== window.location.protocol) {
        showError('The server did not return a valid preview link. Try again.');
        return;
      }
      status.textContent = 'Opening APK preview…';
      window.location.assign(destination.href);
    });
    request.addEventListener('error', () => showError('Could not reach the server. Check your connection and try again.'));
    request.addEventListener('abort', () => showError('Upload was interrupted. Try again.'));
    request.open('POST', uploadForm.action);
    request.setRequestHeader('Accept', 'application/json');
    request.send(data);
  });
}
