import type { CertificateInfo } from '@/api/queries/useCertificates';

const DAY = 86_400;

export function daysLeft(cert: CertificateInfo, nowMs = Date.now()): number {
  return Math.floor((cert.notAfter - nowMs / 1000) / DAY);
}

// Whether a client that asks for this name accepts the certificate; a wildcard covers one label.
export function coversDomain(cert: CertificateInfo, name: string): boolean {
  const host = name.trim().toLowerCase();
  if (!host) return false;
  const parent = host.slice(host.indexOf('.') + 1);
  return cert.domains.some((d) => d === host || (d.startsWith('*.') && d.slice(2) === parent));
}
