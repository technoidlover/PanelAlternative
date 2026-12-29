import type { ConfigureRuntimeInput, RuntimeOption } from '../api/types';

export function defaultEntrypoint(runtime: string): string {
  switch (runtime) {
    case 'node': return 'server.js';
    case 'java': return 'app.jar';
    case 'dotnet': return 'App.dll';
    default: return '';
  }
}

export function isTcpRuntime(runtime: string): boolean {
  return runtime === 'node' || runtime === 'java' || runtime === 'dotnet';
}

export function entrypointError(runtime: string, value: string): string | null {
  if (!isTcpRuntime(runtime)) return null;
  const entrypoint = value || defaultEntrypoint(runtime);
  if (new TextEncoder().encode(entrypoint).length > 128 || entrypoint.includes('..') ||
      !entrypoint.split('/').every((segment) => /^[a-zA-Z0-9][a-zA-Z0-9_.-]*$/.test(segment))) {
    return 'Dùng đường dẫn tương đối trong app/, tối đa 128 byte; không dùng .., khoảng trắng, dấu gạch chéo ngược hoặc ký tự shell/systemd.';
  }
  const extensions = runtime === 'java' ? ['.jar'] : runtime === 'dotnet' ? ['.dll'] : ['.js', '.mjs', '.cjs'];
  return extensions.some((extension) => entrypoint.endsWith(extension))
    ? null : `Entrypoint phải kết thúc bằng ${extensions.join(', ')} (phân biệt hoa thường).`;
}

export function runtimeInput(runtime: RuntimeOption, entrypoint: string): ConfigureRuntimeInput {
  const error = entrypointError(runtime.id, entrypoint);
  if (error) throw new Error(error);
  return {
    runtime: runtime.id,
    ...(runtime.version ? { runtime_version: runtime.version } : {}),
    ...(isTcpRuntime(runtime.id) ? { entrypoint: entrypoint || defaultEntrypoint(runtime.id) } : {}),
  };
}

export function runtimeUploadHint(runtime: string): string | null {
  if (runtime === 'java') return 'Tải JAR chạy được đã build sẵn lên app/ trước khi áp dụng Java 21. Ứng dụng phải dùng PORT và HOST được cấp. Hệ thống không tự build hoặc tạo ứng dụng chào mừng.';
  if (runtime === 'dotnet') return 'Tải DLL ASP.NET Core đã publish dạng framework-dependent cho .NET 10 cùng các tệp runtimeconfig.json, deps.json và toàn bộ tệp đi kèm lên app/ trước khi áp dụng. Hệ thống không tự build hoặc tạo ứng dụng chào mừng.';
  return null;
}
