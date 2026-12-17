(() => {
  const options = {
    year: 'numeric',
    month: 'short',
    day: 'numeric',
    hour: 'numeric',
    minute: '2-digit',
    timeZoneName: 'short',
  };
  const minutes = new Intl.DateTimeFormat(undefined, options);
  const seconds = new Intl.DateTimeFormat(undefined, { ...options, second: '2-digit' });

  for (const time of document.querySelectorAll('time[datetime]')) {
    const timestamp = Date.parse(time.dateTime);
    if (!Number.isFinite(timestamp)) continue;

    const mode = time.dataset.localTime;
    if (mode === 'title') {
      time.title = minutes.format(timestamp);
    } else {
      time.textContent = (mode === 'seconds' ? seconds : minutes).format(timestamp);
    }
  }
})();
