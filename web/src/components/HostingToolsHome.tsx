import { PanelIcon } from './PanelIcon';
import { hostingTools, type HostingTool } from '../utils/tools';
import type { TenantFeatures } from '../api/types';

interface HostingToolsHomeProps {
  scopes: readonly string[];
  features?: TenantFeatures;
  onSelectTool?: (tool: HostingTool) => void;
}

export function HostingToolsHome({ scopes, features, onSelectTool }: HostingToolsHomeProps) {
  const tools = hostingTools(scopes, features);
  const categories = [...new Set(tools.map((tool) => tool.category))];

  return (
    <div className="jupiter-tool-groups">
      {categories.map((category) => (
        <details className="jupiter-tool-group" key={category} open>
          <summary><h2>{category}</h2></summary>
          <div className="jupiter-tool-grid">
            {tools.filter((tool) => tool.category === category).map((tool) => (
              <button type="button" className="jupiter-tool-link" key={tool.id}
                disabled={!onSelectTool} onClick={() => onSelectTool?.(tool.id)}>
                <PanelIcon name={tool.icon} />
                <span>{tool.label}</span>
              </button>
            ))}
          </div>
          {category === 'Email' ? <details className="section-desc tool-help"><summary>Email đang thử nghiệm nội bộ</summary>
            <p>Xác minh quyền sở hữu bằng DNS TXT và xem hộp thư. IMAPS nội bộ chỉ qua SSH tunnel của người vận hành; không có email công khai hoặc gửi thư SMTP.</p>
          </details> : null}
        </details>
      ))}
      {tools.length === 0 ? <p className="section-desc">Phiên hiện tại chưa có quyền truy cập các công cụ hosting.</p> : null}
    </div>
  );
}
