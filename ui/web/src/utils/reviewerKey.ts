// The private key stays in the browser's origin-scoped key store.
export async function reviewerKey(actor: string): Promise<CryptoKeyPair> {
  const db = await new Promise<IDBDatabase>((resolve, reject) => {
    const req = indexedDB.open("sdd-reviewer-keys", 1);
    req.onupgradeneeded = () => req.result.createObjectStore("keys");
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error);
  });
  try {
    const existing = await new Promise<CryptoKeyPair | undefined>((resolve, reject) => {
      const req = db.transaction("keys").objectStore("keys").get(actor);
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => reject(req.error);
    });
    if (existing) return existing;
    const candidate = await crypto.subtle.generateKey("Ed25519", false, ["sign", "verify"]) as CryptoKeyPair;
    return await new Promise<CryptoKeyPair>((resolve, reject) => {
      const tx = db.transaction("keys", "readwrite");
      const store = tx.objectStore("keys");
      const req = store.get(actor);
      let pair = candidate;
      req.onsuccess = () => {
        if (req.result) pair = req.result;
        else store.add(candidate, actor);
      };
      tx.oncomplete = () => resolve(pair);
      tx.onabort = () => reject(tx.error ?? new Error("Не удалось сохранить ключ браузера"));
    });
  } finally {
    db.close();
  }
}

export function asBase64(bytes: ArrayBuffer) {
  return btoa(String.fromCharCode(...new Uint8Array(bytes)));
}
