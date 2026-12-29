import type { PillTone } from '../utils/format';

interface StatusPillProps {
  text: string;
  tone?: PillTone;
  mono?: boolean;
}

export function StatusPill({ text, tone = 'neu', mono = false }: StatusPillProps) {
  return (
    <span className={`pill ${tone}${mono ? ' mono' : ''}`}>
      {text}
    </span>
  );
}
