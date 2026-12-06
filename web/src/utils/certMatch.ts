import { Certificate, FirewallRule } from '../api/client';

export function normalizeDomain(raw: string): string {
  return raw.trim().toLowerCase().replace(/\.$/, '');
}

export function parseDomainsText(text: string): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const part of text.split(/[\s,]+/)) {
    const d = normalizeDomain(part);
    if (d && !seen.has(d)) {
      seen.add(d);
      out.push(d);
    }
  }
  return out;
}

/**
 * Checks whether a site domain is covered by a certificate SAN pattern
 * (supports exact match and RFC 6125 single-level wildcard `*.example.com`).
 */
export function domainMatchesPattern(rawDomain: string, rawPattern: string): boolean {
  const domain = normalizeDomain(rawDomain);
  const pattern = normalizeDomain(rawPattern);
  if (!domain || !pattern) return false;
  if (domain === pattern) return true;

  if (pattern.startsWith('*.')) {
    const base = pattern.slice(2);
    if (!base || !domain.endsWith('.' + base)) return false;
    const prefix = domain.slice(0, domain.length - base.length - 1);
    return prefix.length > 0 && !prefix.includes('.');
  }
  return false;
}

export function certDaysLeft(cert: Certificate): number {
  if (!cert.notAfter) return 0;
  return Math.ceil((new Date(cert.notAfter).getTime() - Date.now()) / 86400000);
}

export function isCertExpired(cert: Certificate): boolean {
  if (!cert.notAfter) return false;
  return new Date(cert.notAfter).getTime() <= Date.now();
}

export function isCertExpiringSoon(cert: Certificate): boolean {
  return !isCertExpired(cert) && certDaysLeft(cert) <= 30;
}

export interface CertCoverage {
  matched: string[];
  unmatched: string[];
  fullMatch: boolean;
  partialMatch: boolean;
  exactCount: number;
}

export function evaluateCertCoverage(cert: Certificate, siteDomains: string[]): CertCoverage {
  const certDomains = (cert.domains || []).map(normalizeDomain).filter(Boolean);
  const matched: string[] = [];
  const unmatched: string[] = [];
  let exactCount = 0;

  for (const raw of siteDomains) {
    const d = normalizeDomain(raw);
    if (!d) continue;
    let isMatched = false;
    let isExact = false;
    for (const pat of certDomains) {
      if (pat === d) {
        isMatched = true;
        isExact = true;
        break;
      }
      if (domainMatchesPattern(d, pat)) {
        isMatched = true;
      }
    }
    if (isMatched) {
      matched.push(d);
      if (isExact) exactCount++;
    } else {
      unmatched.push(d);
    }
  }

  return {
    matched,
    unmatched,
    fullMatch: siteDomains.length > 0 && unmatched.length === 0,
    partialMatch: matched.length > 0 && unmatched.length > 0,
    exactCount,
  };
}

export function findBestMatchingCert(
  certs: Certificate[],
  siteDomains: string[]
): Certificate | null {
  if (siteDomains.length === 0 || certs.length === 0) return null;

  const candidates = certs
    .map((cert) => ({
      cert,
      coverage: evaluateCertCoverage(cert, siteDomains),
      expired: isCertExpired(cert),
      daysLeft: certDaysLeft(cert),
    }))
    .filter((item) => item.coverage.fullMatch);

  if (candidates.length === 0) return null;

  candidates.sort((a, b) => {
    if (a.expired !== b.expired) return a.expired ? 1 : -1;
    if (a.coverage.exactCount !== b.coverage.exactCount) {
      return b.coverage.exactCount - a.coverage.exactCount;
    }
    return b.daysLeft - a.daysLeft;
  });

  return candidates[0].cert;
}

export interface CertDomainOption {
  domain: string;
  certId: string;
  certName: string;
  isWildcard: boolean;
  wildcardBase?: string;
  expired: boolean;
  daysLeft: number;
}

export function buildCertDomainOptions(certs: Certificate[]): CertDomainOption[] {
  const map = new Map<string, CertDomainOption>();

  for (const cert of certs) {
    const expired = isCertExpired(cert);
    const daysLeft = certDaysLeft(cert);
    for (const rawDomain of cert.domains || []) {
      const domain = normalizeDomain(rawDomain);
      if (!domain) continue;
      const isWildcard = domain.startsWith('*.');
      const option: CertDomainOption = {
        domain,
        certId: cert.id,
        certName: cert.name,
        isWildcard,
        wildcardBase: isWildcard ? domain.slice(2) : undefined,
        expired,
        daysLeft,
      };
      const existing = map.get(domain);
      if (
        !existing ||
        (existing.expired && !option.expired) ||
        (existing.expired === option.expired && option.daysLeft > existing.daysLeft)
      ) {
        map.set(domain, option);
      }
    }
  }

  return Array.from(map.values()).sort((a, b) => {
    if (a.expired !== b.expired) return a.expired ? 1 : -1;
    if (a.isWildcard !== b.isWildcard) return a.isWildcard ? 1 : -1;
    return a.domain.localeCompare(b.domain);
  });
}

export function portMatchesSpec(port: number, spec: string): boolean {
  if (!spec || port < 1 || port > 65535) return false;
  for (const raw of spec.split(',')) {
    const p = raw.trim();
    if (!p) continue;
    if (p.includes('-')) {
      const [aStr, bStr] = p.split('-', 2);
      const a = Number(aStr);
      const b = Number(bStr);
      if (Number.isInteger(a) && Number.isInteger(b) && port >= a && port <= b) {
        return true;
      }
    } else {
      const n = Number(p);
      if (Number.isInteger(n) && n === port) {
        return true;
      }
    }
  }
  return false;
}

export function isPortCoveredByFirewallRules(rules: FirewallRule[], port: number): boolean {
  for (const r of rules) {
    if (!r.enabled) continue;
    if ((r.action || '').toLowerCase() !== 'allow') continue;
    const proto = (r.protocol || '').toLowerCase();
    if (proto !== 'any' && proto !== 'tcp') continue;
    const remote = (r.remoteAddress || '').trim().toLowerCase();
    if (remote !== '' && remote !== 'any' && remote !== '*') continue;
    if (portMatchesSpec(port, r.port)) return true;
  }
  return false;
}
