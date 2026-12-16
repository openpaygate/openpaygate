export type Lang = 'zh' | 'en';

export type ScannerHealth = {
  chain: string;
  status: string;
  latest_block: number;
  scanned_block: number;
  lag_blocks: number;
  last_error?: string;
};

export type CatalogToken = {
  symbol: string;
  contract_address: string;
  decimals: number;
  explorer_token_url?: string;
};

export type CatalogChain = {
  id: string;
  name: string;
  family: string;
  token_standard: string;
  evm_chain_id?: number;
  required_confirmations: number;
  scanner_active: boolean;
  tokens: CatalogToken[];
};

export type ChainConfigToken = {
  id: string;
  chain_id: string;
  symbol: string;
  aliases: string[];
  contract_address: string;
  decimals: number;
  is_enabled: boolean;
  sort_order: number;
  explorer_token_url?: string;
};

export type ChainConfigItem = {
  chain_id: string;
  name: string;
  family: string;
  token_standard: string;
  evm_chain_id?: number;
  explorer_tx_base_url: string;
  explorer_token_base_url: string;
  rpc_urls: string[];
  has_api_key: boolean;
  required_confirmations: number;
  reorg_lookback_blocks: number;
  max_scan_block_range: number;
  is_enabled: boolean;
  scanner_active: boolean;
  sort_order: number;
  tokens: ChainConfigToken[];
};

export type NavPage =
  | 'overview'
  | 'projects'
  | 'wallets'
  | 'chains'
  | 'orders'
  | 'orphans'
  | 'webhooks'
  | 'settings'
  | 'security';

export type ModalKind =
  | null
  | 'create_project'
  | 'edit_project'
  | 'add_wallet'
  | 'create_test_order'
  | 'show_secrets'
  | 'edit_chain'
  | 'add_chain'
  | 'add_token';
