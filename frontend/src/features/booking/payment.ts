/** Leaves for the hosted payment page. Only web addresses are followed. */
export function openPayment(url: string) {
  if (/^https?:\/\//.test(url)) window.location.assign(url);
}
