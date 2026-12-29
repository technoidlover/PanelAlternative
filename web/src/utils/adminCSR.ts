export interface AdminCSR { id:string;hostname:string;algorithm:'ECDSA-P256';csr_pem:string;sha256:string;created_at:string }
export function validCSRHostname(value:string):boolean {
  return value.length<=253 && !/^\d+(?:\.\d+){3}$/.test(value) && value.split('.').length>=2 && value.split('.').every(p=>/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(p));
}
export function validAdminCSR(value:unknown,hostname:string):value is AdminCSR {
  if(!value||typeof value!=='object')return false;const v=value as Record<string,unknown>;
  return validCSRHostname(hostname)&&v.hostname===hostname&&typeof v.id==='string'&&/^csr_[a-f0-9]{24}$/.test(v.id)&&v.id.length===28&&v.algorithm==='ECDSA-P256'&&typeof v.csr_pem==='string'&&v.csr_pem.length<=8192&&/^-----BEGIN CERTIFICATE REQUEST-----\n[A-Za-z0-9+/=\n]+-----END CERTIFICATE REQUEST-----\n?$/.test(v.csr_pem)&&typeof v.sha256==='string'&&/^[a-f0-9]{64}$/.test(v.sha256)&&v.sha256.length===64&&typeof v.created_at==='string'&&Number.isFinite(Date.parse(v.created_at));
}
