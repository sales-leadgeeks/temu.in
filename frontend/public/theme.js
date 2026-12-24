// Runs before the first paint, so a dark-theme visitor never sees a white
// flash. It is a file and not an inline script because the security policy
// forbids inline scripts.
try {
  var choice = localStorage.getItem('temu.theme');
  if (choice === 'dark' || (choice !== 'light' && matchMedia('(prefers-color-scheme: dark)').matches)) {
    document.documentElement.classList.add('dark');
  }
  if (localStorage.getItem('temu.lang') === 'en') document.documentElement.lang = 'en';
} catch {
  // Storage is blocked: the light theme is fine.
}
