import { useSyncExternalStore } from 'react';

const DB_NAME = 'dalan-look';
const STORE = 'files';
const PHOTO_KEY = 'photo';
const MAX_SIDE = 2200;
const JPEG_QUALITY = 0.88;

function openStore(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(DB_NAME, 1);
    req.onupgradeneeded = () => req.result.createObjectStore(STORE);
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error ?? new Error('indexedDB'));
  });
}

async function inStore<T>(
  mode: IDBTransactionMode,
  run: (store: IDBObjectStore) => IDBRequest<T>,
): Promise<T> {
  const db = await openStore();
  try {
    return await new Promise<T>((resolve, reject) => {
      const tx = db.transaction(STORE, mode);
      const req = run(tx.objectStore(STORE));
      tx.oncomplete = () => resolve(req.result);
      tx.onerror = () => reject(tx.error ?? new Error('indexedDB'));
      tx.onabort = () => reject(tx.error ?? new Error('indexedDB'));
    });
  } finally {
    db.close();
  }
}

export function fitWithin(width: number, height: number, max: number) {
  const scale = Math.min(1, max / Math.max(width, height));
  return { width: Math.round(width * scale), height: Math.round(height * scale) };
}

async function shrink(file: Blob): Promise<Blob> {
  const bitmap = await createImageBitmap(file);
  const size = fitWithin(bitmap.width, bitmap.height, MAX_SIDE);
  const canvas = document.createElement('canvas');
  canvas.width = size.width;
  canvas.height = size.height;
  canvas.getContext('2d')?.drawImage(bitmap, 0, 0, size.width, size.height);
  bitmap.close();
  return new Promise((resolve, reject) =>
    canvas.toBlob(
      (blob) => (blob ? resolve(blob) : reject(new Error('canvas'))),
      'image/jpeg',
      JPEG_QUALITY,
    ),
  );
}

let url: string | null = null;
let loading = false;
const listeners = new Set<() => void>();

function show(blob: Blob | undefined) {
  if (!blob) return;
  if (url) URL.revokeObjectURL(url);
  url = URL.createObjectURL(blob);
  listeners.forEach((fn) => fn());
}

function loadOnce() {
  if (loading || typeof indexedDB === 'undefined') return;
  loading = true;
  inStore<Blob | undefined>('readonly', (store) => store.get(PHOTO_KEY)).then(show, () => {});
}

// The picture never leaves this browser: it is kept in IndexedDB and shown from there.
export async function savePhoto(file: Blob): Promise<void> {
  const blob = await shrink(file);
  loading = true;
  show(blob);
  // With storage blocked (private windows) the picture still shows until the tab closes.
  await inStore('readwrite', (store) => store.put(blob, PHOTO_KEY)).catch(() => {});
}

function subscribe(fn: () => void) {
  listeners.add(fn);
  loadOnce();
  return () => {
    listeners.delete(fn);
  };
}

export function usePhotoUrl(): string | null {
  return useSyncExternalStore(
    subscribe,
    () => url,
    () => null,
  );
}
