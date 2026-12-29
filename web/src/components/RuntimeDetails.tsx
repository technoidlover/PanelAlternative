import type { Account } from '../api/types';
import { defaultEntrypoint, isTcpRuntime, runtimeUploadHint } from '../utils/runtime';

export function RuntimeDetails({ account }: { account: Account }) {
  const runtime = account.runtime || 'static';
  return (
    <>
      <div className="kv-row">
        <dt className="kv-key">Runtime hiện tại</dt>
        <dd className="kv-val mono">{runtime}{account.runtime_version ? ` ${account.runtime_version}` : ''}</dd>
      </div>
      {isTcpRuntime(runtime) ? (
        <>
          <div className="kv-row">
            <dt className="kv-key">Entrypoint trong app/</dt>
            <dd className="kv-val mono">{account.entrypoint || defaultEntrypoint(runtime)}</dd>
          </div>
          <div className="kv-row">
            <dt className="kv-key">Cổng nội bộ được cấp</dt>
            <dd className="kv-val mono">{account.node_port || 'Chưa được cấp'}</dd>
          </div>
        </>
      ) : null}
      {!isTcpRuntime(runtime) && account.node_port ? (
        <div className="kv-row">
          <dt className="kv-key">Cổng nội bộ được giữ chỗ</dt>
          <dd className="kv-val mono">{account.node_port} (giữ đến khi xóa tài khoản)</dd>
        </div>
      ) : null}
      {runtimeUploadHint(runtime) ? (
        <div className="kv-row">
          <dt className="kv-key">Tệp ứng dụng</dt>
          <dd className="kv-val">{runtimeUploadHint(runtime)}</dd>
        </div>
      ) : null}
      {isTcpRuntime(runtime) || runtime === 'php' ? (
        <div className="kv-row">
          <dt className="kv-key">Kết nối ứng dụng</dt>
          <dd className="kv-val">Chỉ kết nối loopback; chưa gọi được API bên ngoài.</dd>
        </div>
      ) : null}
    </>
  );
}
