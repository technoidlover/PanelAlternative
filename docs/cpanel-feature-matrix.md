# cPanel 138 feature parity inventory

Reference: live API and UI inspection on 118.27.117.204, cPanel/WHM11.138.0.36, 06/12/2026.

Feature flags include legacy and optional vendor extensions. Enabled on the sample does not prove a current visible UI, license entitlement or a completed backend in this project. The native API is not wire-compatible with WHM API1/UAPI.

| Feature ID | Reference label | Group | Sample flag | Native status | Evidence / remaining scope |
| --- | --- | --- | --- | --- | --- |
| mysql | MySQL | Databases | enabled | partial | MariaDB native and credential CRUD; advanced grants/tools/import pending. |
| phpmyadmin | PhpMyAdmin | Databases | enabled | pending | Not implemented in the native panel yet. |
| phppgadmin | PhpPgAdmin | Databases | enabled | pending | Not implemented in the native panel yet. |
| postgres | PostgreSQL | Databases | enabled | partial | PostgreSQL native and credential CRUD; advanced grants/tools/import pending. |
| addondomains | Addon Domains | Domains & DNS | enabled | partial | Primary/alias reservations; independent per-domain websites pending. |
| zoneedit | Advanced Zone Editor (All DNS records except MX) | Domains & DNS | enabled | pending | Not implemented in the native panel yet. |
| parkeddomains | Alias Domains | Domains & DNS | enabled | partial | HTTP aliases of the same website; per-domain document roots pending. |
| dynamicdns | Dynamic DNS | Domains & DNS | enabled | pending | Not implemented in the native panel yet. |
| dnssec | Manage DNSSEC | Domains & DNS | enabled | pending | Not implemented in the native panel yet. |
| primarydomain_rename | Primary Domain Rename | Domains & DNS | enabled | pending | Not implemented in the native panel yet. |
| redirects | Redirects | Domains & DNS | enabled | pending | Not implemented in the native panel yet. |
| simplezoneedit | Simple Zone Editor (Custom A and CNAME records only) | Domains & DNS | enabled | pending | Not implemented in the native panel yet. |
| subdomainstats | Subdomain Stats | Domains & DNS | enabled | pending | Not implemented in the native panel yet. |
| subdomains | Subdomains | Domains & DNS | enabled | partial | Alias hostnames supported; independent subdomain website workflow pending. |
| csvimport | Address Importer | Email | enabled | pending | Not implemented in the native panel yet. |
| spamassassin | Apache SpamAssassin™ | Email | enabled | pending | Not implemented in the native panel yet. |
| spambox | Apache SpamAssassin™ Spam Box | Email | enabled | pending | Not implemented in the native panel yet. |
| autoresponders | Autoresponders | Email | enabled | pending | Not implemented in the native panel yet. |
| boxtrapper | BoxTrapper | Email | enabled | pending | Not implemented in the native panel yet. |
| caldavcarddav | Calendars and Contacts | Email | enabled | pending | Not implemented in the native panel yet. |
| greylist | Configure Greylisting | Email | enabled | pending | Not implemented in the native panel yet. |
| defaultaddress | Default Address | Email | enabled | pending | Not implemented in the native panel yet. |
| popaccts | Email Accounts | Email | enabled | partial | Mailbox CRUD and private IMAP staging; public delivery/submission pending. |
| emailarchive | Email Archiving | Email | enabled | pending | Not implemented in the native panel yet. |
| emailauth | Email Deliverability (Authentication) | Email | enabled | pending | Not implemented in the native panel yet. |
| email_disk_usage | Email Disk Usage | Email | enabled | pending | Not implemented in the native panel yet. |
| emaildomainfwd | Email Domain Forwarding | Email | enabled | pending | Not implemented in the native panel yet. |
| blockers | Email Filtering Manager | Email | enabled | pending | Not implemented in the native panel yet. |
| changemx | Email Routing (MX records and Zone Editor) | Email | enabled | pending | Not implemented in the native panel yet. |
| emailtrace | Email Trace | Email | enabled | pending | Not implemented in the native panel yet. |
| forwarders | Forwarder Manager | Email | enabled | pending | Not implemented in the native panel yet. |
| lists | Mailing Lists | Email | enabled | pending | Not implemented in the native panel yet. |
| webmail | Webmail | Email | enabled | pending | Not implemented in the native panel yet. |
| backup | Backup Manager | Files & Backup | enabled | partial | Local PostgreSQL/MariaDB backup and restore to new DB; full-account/off-node/scheduler pending. |
| webprotect | Directory Privacy | Files & Backup | enabled | pending | Not implemented in the native panel yet. |
| diskusageviewer | Disk Usage Viewer | Files & Backup | enabled | partial | Account disk/inode quota and usage; directory-level usage reports pending. |
| ftpaccts | FTP Account Manager | Files & Backup | enabled | pending | Not implemented in the native panel yet. |
| ftpsetup | FTP Settings | Files & Backup | enabled | pending | Not implemented in the native panel yet. |
| filemanager | File Manager | Files & Backup | enabled | partial | List/upload/download/editor/directories/delete; rename/archive/search/permissions pending. |
| filerestoration | File and Directory Restoration | Files & Backup | enabled | pending | Not implemented in the native panel yet. |
| version_control | Git™ Version Control | Files & Backup | enabled | pending | Not implemented in the native panel yet. |
| cpanelpro_images | Images | Files & Backup | enabled | pending | Not implemented in the native panel yet. |
| webdisk | Web Disk | Files & Backup | enabled | pending | Not implemented in the native panel yet. |
| analog | Analog Stats | Metrics | enabled | pending | Not implemented in the native panel yet. |
| awstats | Awstats | Metrics | enabled | pending | Not implemented in the native panel yet. |
| bandwidth | Bandwidth Stats | Metrics | enabled | pending | Not implemented in the native panel yet. |
| errlog | Error Log | Metrics | enabled | pending | Not implemented in the native panel yet. |
| lastvisits | Latest Visitors | Metrics | enabled | pending | Not implemented in the native panel yet. |
| statselect | Metrics Editor | Metrics | enabled | pending | Not implemented in the native panel yet. |
| rawlog | Raw Access Logs | Metrics | enabled | pending | Not implemented in the native panel yet. |
| serverstatus | Server Status Viewer | Metrics | enabled | partial | Native host/process/DB/agent status implemented; Apache status viewer is not implemented. |
| webalizer | Webalizer | Metrics | enabled | pending | Not implemented in the native panel yet. |
| ai-assistant | AI Assistant | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| ai-assistant-actions | AI Assistant Actions | Preferences & Extensions | disabled | pending | Not implemented in the native panel yet. |
| api_shell | API Shell (for developers) | Preferences & Extensions | disabled | pending | Not implemented in the native panel yet. |
| apitokens | API Tokens | Preferences & Extensions | enabled | partial | Admin API-key creation/revocation; tenant token UI and complete key manager pending. |
| agora | Agora Shopping Cart | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| setlang | Change Language | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| chat | Chat Rooms | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| updatecontact | Contact Information | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| counter | Counter | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| dirselector | Directory Selection Popup | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| ea_podman | EA4 - Containers (ea-podman) | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| traceaddy | Email Delivery Route (deprecated) | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| errpgs | Error Pages | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| fantastico | Fantastico | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| getstart | Getting Started Wizard | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| indexmanager | Index Manager | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| clock | Java Clock | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| countdown | Java Countdown | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| mcp-connection | MCP Connection | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| bbs | PHPBB2 | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| password | Password & Security | Preferences & Extensions | enabled | partial | Admin/tenant password login and self-change; operator admin reset/disable. MFA and self-service recovery pending. |
| tls_wizard | SSL/TLS Wizard | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| searchsubmit | Search Engine Submit Tool | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| koality | Site Quality Monitoring | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| sitejet | Sitejet Builder | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| socialbee | Social Media Management | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| cpanelpro_support | Support System Submission | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| theme-switch | Theme Switching | Preferences & Extensions | enabled | implemented | Meridian/Jupiter selection for admin/user with persistent browser preference. |
| nettools | Track DNS | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| updatenotificationprefs | Update Notification Preferences | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| user_manager | User Manager | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| videotut | Video Tutorials | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| market | cPanel Market | Preferences & Extensions | enabled | pending | Not implemented in the native panel yet. |
| autossl | AutoSSL | Security | enabled | pending | Not implemented in the native panel yet. |
| pgp | Encryption (PGP/GPG) | Security | enabled | pending | Not implemented in the native panel yet. |
| hotlink | Hotlink Protection | Security | enabled | pending | Not implemented in the native panel yet. |
| ipdeny | IP Blocker | Security | enabled | pending | Not implemented in the native panel yet. |
| cpanelpro_leechprotect | Leech Protect (requires Directory Privacy) | Security | enabled | pending | Not implemented in the native panel yet. |
| modsecurity | ModSecurity™ Domain Manager | Security | disabled | pending | Not implemented in the native panel yet. |
| ssh | SSH Access & Terminal | Security | enabled | partial | SFTP/SSH-key/chroot lifecycle; interactive terminal/shell pending. |
| sslinstall | SSL Host Installer | Security | enabled | pending | Not implemented in the native panel yet. |
| sslmanager | SSL/TLS | Security | enabled | pending | Not implemented in the native panel yet. |
| twofactorauth | Two-Factor Authentication (Google Authenticator) | Security | enabled | pending | Not implemented in the native panel yet. |
| clamavconnector_scan | Virus Scanner | Security | enabled | pending | Not implemented in the native panel yet. |
| webapp | AI App Hosting | Software & Automation | enabled | pending | Not implemented in the native panel yet. |
| handlers | Apache Handlers | Software & Automation | enabled | pending | Not implemented in the native panel yet. |
| passengerapps | Application Manager | Software & Automation | disabled | pending | Not implemented in the native panel yet. |
| cgi | CGI Center | Software & Automation | enabled | pending | Not implemented in the native panel yet. |
| cron | Cron Jobs | Software & Automation | enabled | pending | Not implemented in the native panel yet. |
| ea-php83 | EA4 - Allow PHP 8.3 | Software & Automation | enabled | pending | Not implemented in the native panel yet. |
| ea-php84 | EA4 - Allow PHP 8.4 | Software & Automation | enabled | pending | Not implemented in the native panel yet. |
| mime | MIME Types | Software & Automation | enabled | pending | Not implemented in the native panel yet. |
| multiphp_ini_editor | MultiPHP INI Editor | Software & Automation | enabled | pending | Not implemented in the native panel yet. |
| multiphp | MultiPHP Manager | Software & Automation | enabled | partial | One PHP8.3 runtime per account; multiversion/per-domain manager pending. |
| optimizews | Optimize Website | Software & Automation | enabled | pending | Not implemented in the native panel yet. |
| modules-php-pear | PHP Pear Packages | Software & Automation | enabled | pending | Not implemented in the native panel yet. |
| modules-perl | Perl Modules | Software & Automation | enabled | pending | Not implemented in the native panel yet. |
| php-config | See PHP Configuration | Software & Automation | enabled | partial | Assigned PHP runtime details; PHP configuration editor pending. |
| scgiwrap | Simple CGI Wrapper | Software & Automation | enabled | pending | Not implemented in the native panel yet. |
