import type { Account, CreatePlanInput, Plan, PlanLimits } from '../api/types';

export const planLimitFields = [
  ['cpu_percent', 'CPU (%)'],
  ['memory_bytes', 'RAM (byte)'],
  ['tasks_max', 'Tasks tối đa'],
  ['disk_bytes', 'Đĩa (byte)'],
  ['inodes', 'Inode'],
] as const satisfies readonly (readonly [keyof PlanLimits, string])[];

export type PlanForm = Record<keyof CreatePlanInput, string>;

const planLimitRanges = {
  cpu_percent: { min: 1, max: 1600, error: 'CPU phải từ 1 đến 1600%.' },
  memory_bytes: { min: 67108864, max: 17179869184, error: 'RAM phải từ 67108864 đến 17179869184 byte.' },
  tasks_max: { min: 16, max: 4096, error: 'Tasks tối đa phải từ 16 đến 4096.' },
  disk_bytes: { min: 8388608, max: 8589934592, error: 'Đĩa phải từ 8388608 đến 8589934592 byte.' },
  inodes: { min: 32, max: 1000000, error: 'Inode phải từ 32 đến 1000000.' },
} satisfies Record<keyof PlanLimits, { min: number; max: number; error: string }>;

export function planForm(plan?: Plan): PlanForm {
  return {
    name: plan?.name ?? '',
    cpu_percent: plan ? String(plan.cpu_percent) : '',
    memory_bytes: plan ? String(plan.memory_bytes) : '',
    tasks_max: plan ? String(plan.tasks_max) : '',
    disk_bytes: plan ? String(plan.disk_bytes) : '',
    inodes: plan ? String(plan.inodes) : '',
  };
}

export function validatePlanForm(form: PlanForm): Partial<Record<keyof PlanForm, string>> {
  const errors: Partial<Record<keyof PlanForm, string>> = {};
  if (!/^[a-z][a-z0-9_-]{0,63}$/.test(form.name.trim())) {
    errors.name = 'Tên gói phải gồm 1 đến 64 ký tự, bắt đầu bằng chữ thường a-z, chỉ chứa a-z, 0-9, dấu gạch dưới hoặc gạch nối.';
  }
  for (const [key] of planLimitFields) {
    const value = form[key].trim();
    const number = Number(value);
    const range = planLimitRanges[key];
    if (!/^\d+$/.test(value) || !Number.isSafeInteger(number) || number <= 0) {
      errors[key] = 'Nhập số nguyên dương trong phạm vi số an toàn.';
    } else if (number < range.min || number > range.max) {
      errors[key] = range.error;
    } else if (key === 'disk_bytes' && number % 1024 !== 0) {
      errors[key] = 'Dung lượng đĩa phải là bội số của 1024 byte.';
    }
  }
  return errors;
}

export function planInput(form: PlanForm): CreatePlanInput {
  if (Object.keys(validatePlanForm(form)).length) throw new Error('Thông số gói không hợp lệ.');
  return { name: form.name.trim(), cpu_percent: Number(form.cpu_percent), memory_bytes: Number(form.memory_bytes),
    tasks_max: Number(form.tasks_max), disk_bytes: Number(form.disk_bytes), inodes: Number(form.inodes) };
}

export function activePlans(plans: readonly Plan[]): Plan[] {
  return plans.filter((plan) => plan.active === true);
}

export function validPlan(value: unknown): value is Plan {
  if (!value || typeof value !== 'object') return false;
  const plan = value as Plan;
  return typeof plan.name === 'string' && !!plan.name.trim() && typeof plan.active === 'boolean' &&
    Number.isSafeInteger(plan.version) && plan.version > 0 &&
    planLimitFields.every(([field]) => Number.isSafeInteger(plan[field]) && plan[field] > 0) &&
    Object.keys(validatePlanForm(planForm(plan))).length === 0;
}

export function canApplyPlan(account: Pick<Account, 'plan_name' | 'plan_version'>, plan: Plan | undefined): boolean {
  return !!plan?.active && (plan.name !== account.plan_name || plan.version !== account.plan_version);
}
