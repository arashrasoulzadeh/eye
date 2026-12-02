const DB_NAME = "eye-durable-sdk-v1";
const STORE = "queues";

function openDatabase(): Promise<IDBDatabase> {
  return new Promise((resolve,reject) => {
    if (typeof indexedDB === "undefined") { reject(new Error("[eye] IndexedDB unavailable")); return; }
    const request = indexedDB.open(DB_NAME,1);
    let blocked = false;
    request.onupgradeneeded = () => {
      if (!request.result.objectStoreNames.contains(STORE)) request.result.createObjectStore(STORE);
    };
    request.onblocked = () => { blocked = true; reject(new Error("[eye] IndexedDB upgrade blocked")); };
    request.onerror = () => reject(request.error ?? new Error("[eye] IndexedDB open failed"));
    request.onsuccess = () => {
      const db = request.result;
      if (blocked) { db.close(); return; }
      db.onversionchange = () => db.close();
      resolve(db);
    };
  });
}

// Never resolve an operation on request success alone: an aborted transaction
// must reject even if the request itself succeeded. No transaction spans fetch.
async function transact<T>(mode: IDBTransactionMode, work: (store: IDBObjectStore) => IDBRequest<T>): Promise<T> {
  const db = await openDatabase();
  try {
    return await new Promise<T>((resolve,reject) => {
      const tx = db.transaction(STORE,mode);
      let result: T;
      tx.oncomplete = () => resolve(result);
      tx.onabort = () => reject(tx.error ?? new Error("[eye] IndexedDB transaction aborted"));
      tx.onerror = () => reject(tx.error ?? new Error("[eye] IndexedDB transaction failed"));
      try {
        const request = work(tx.objectStore(STORE));
        request.onsuccess = () => { result = request.result; };
      } catch (error) {
        try { tx.abort(); } catch { /* transaction may already have ended */ }
        reject(error);
      }
    });
  } finally { db.close(); }
}

export function readQueue<T>(key: string): Promise<T | undefined> {
  return transact<T | undefined>("readonly",store=>store.get(key));
}
export async function writeQueue<T>(key: string, value: T): Promise<void> {
  await transact("readwrite",store=>store.put(value,key));
}
export async function deleteQueue(key: string): Promise<void> {
  await transact("readwrite",store=>store.delete(key));
}

// Web Locks coordinates the full read/network/reconcile operation across
// tabs, workers and instances of this SDK in the same storage partition.
// Fail closed rather than silently overwrite another writer's queue.
export async function withQueueLock<T>(key: string, work: () => Promise<T>, signal?: AbortSignal): Promise<T> {
  if (typeof navigator === "undefined" || !navigator.locks?.request) {
    throw new Error("[eye] durable queue requires browser Web Locks support");
  }
  return navigator.locks.request("eye-durable-sdk-v1:"+key,{mode:"exclusive",signal},async()=>work());
}
