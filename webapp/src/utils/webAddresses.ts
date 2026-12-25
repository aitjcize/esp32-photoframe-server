// The addresses a frame or schedule shows pictures from, edited as text with
// one on each line.
export const addressesIn = (text: string) =>
  text
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean);

const isAddress = (address: string) => {
  try {
    const url = new URL(address);
    return /^https?:$/.test(url.protocol) && !!url.host;
  } catch {
    return false;
  }
};

// What keeps the text from being saved; '' for nothing.
export const addressProblem = (text: string) => {
  const addresses = addressesIn(text);
  if (!addresses.length) return 'Enter the address of a picture';
  return addresses.every(isAddress)
    ? ''
    : 'Each line must be an http:// or https:// address';
};
