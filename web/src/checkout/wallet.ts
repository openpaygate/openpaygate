import type { CheckoutState, Lang } from './types';

export function decimalToRawBigInt(amountStr: string, decimals: number): bigint {
  const clean = amountStr.trim();
  const [intPart, fracPart = ''] = clean.split('.');
  const paddedFrac = fracPart.slice(0, decimals).padEnd(decimals, '0');
  return BigInt((intPart || '0') + paddedFrac);
}

export function encodeERC20Transfer(toAddr: string, rawAmount: bigint): string {
  const selector = '0xa9059cbb';
  const addrHex = toAddr.toLowerCase().replace(/^0x/, '').padStart(64, '0');
  const amtHex = rawAmount.toString(16).padStart(64, '0');
  return selector + addrHex + amtHex;
}

export const KNOWN_EVM_CHAINS: Record<
  number,
  { chainName: string; nativeCurrency: { name: string; symbol: string; decimals: number }; rpcUrls: string[]; blockExplorerUrls: string[] }
> = {
  56: {
    chainName: 'BNB Smart Chain',
    nativeCurrency: { name: 'BNB', symbol: 'BNB', decimals: 18 },
    rpcUrls: ['https://bsc-dataseed.binance.org'],
    blockExplorerUrls: ['https://bscscan.com'],
  },
  8453: {
    chainName: 'Base',
    nativeCurrency: { name: 'Ether', symbol: 'ETH', decimals: 18 },
    rpcUrls: ['https://mainnet.base.org'],
    blockExplorerUrls: ['https://basescan.org'],
  },
  137: {
    chainName: 'Polygon PoS',
    nativeCurrency: { name: 'POL', symbol: 'POL', decimals: 18 },
    rpcUrls: ['https://polygon-rpc.com'],
    blockExplorerUrls: ['https://polygonscan.com'],
  },
  42161: {
    chainName: 'Arbitrum One',
    nativeCurrency: { name: 'Ether', symbol: 'ETH', decimals: 18 },
    rpcUrls: ['https://arb1.arbitrum.io/rpc'],
    blockExplorerUrls: ['https://arbiscan.io'],
  },
  10: {
    chainName: 'OP Mainnet',
    nativeCurrency: { name: 'Ether', symbol: 'ETH', decimals: 18 },
    rpcUrls: ['https://mainnet.optimism.io'],
    blockExplorerUrls: ['https://optimistic.etherscan.io'],
  },
};

/**
 * Builds a standards-compliant wallet payment URI (EIP-681 for EVM, Solana Pay for Solana)
 * that pre-fills token contract and exact fingerprint amount in compatible wallets.
 * Returns null if the active chain does not have a reliable payment URI standard (e.g. Tron).
 */
export function buildPaymentURI(state: CheckoutState, merchantTitle: string): string | null {
  if (!state.receive_address || !state.expected_amount || !state.contract_address) return null;
  if (state.chain_family === 'solana') {
    return `solana:${state.receive_address}?amount=${encodeURIComponent(state.expected_amount)}&spl-token=${encodeURIComponent(state.contract_address)}&label=${encodeURIComponent(merchantTitle)}`;
  }
  if (state.chain_family === 'evm' || (!state.chain_family && state.evm_chain_id)) {
    try {
      const raw = decimalToRawBigInt(state.expected_amount, state.decimals ?? 6).toString();
      const chainPart = state.evm_chain_id ? `@${state.evm_chain_id}` : '';
      return `ethereum:${state.contract_address}${chainPart}/transfer?address=${state.receive_address}&uint256=${raw}`;
    } catch {
      return null;
    }
  }
  return null;
}

export type MobileWalletLink = {
  id: string;
  label: string;
  href: string;
};

/**
 * Returns universal / deep links so mobile browser payers can jump directly
 * into their wallet's built-in dApp browser or Solana Pay handler.
 */
export function getMobileWalletLinks(state: CheckoutState, pageUrl: string, merchantTitle: string): MobileWalletLink[] {
  const cleanPageUrl = pageUrl.replace(/^https?:\/\//i, '');
  const encodedPageUrl = encodeURIComponent(pageUrl);

  if (state.chain_family === 'solana') {
    const solanaPay = buildPaymentURI(state, merchantTitle);
    const links: MobileWalletLink[] = [];
    if (solanaPay) {
      links.push({ id: 'solana-pay', label: 'Solana Pay', href: solanaPay });
    }
    links.push(
      { id: 'phantom', label: 'Phantom', href: `https://phantom.app/ul/browse/${encodedPageUrl}?ref=${encodedPageUrl}` },
      { id: 'okx', label: 'OKX Wallet', href: `okx://wallet/dapp/url?dappUrl=${encodedPageUrl}` }
    );
    return links;
  }

  if (state.chain_family === 'tron') {
    const tronParam = encodeURIComponent(JSON.stringify({ url: pageUrl, action: 'open', protocol: 'tronlink', version: '1.0' }));
    return [
      { id: 'tronlink', label: 'TronLink', href: `tronlinkoutside://pull.activity?param=${tronParam}` },
      { id: 'okx', label: 'OKX Wallet', href: `okx://wallet/dapp/url?dappUrl=${encodedPageUrl}` },
      { id: 'imtoken', label: 'imToken', href: `imtokenv2://navigate/DappView?url=${encodedPageUrl}` },
    ];
  }

  // EVM chains
  return [
    { id: 'metamask', label: 'MetaMask', href: `https://link.metamask.io/dapp/${cleanPageUrl}` },
    { id: 'okx', label: 'OKX Wallet', href: `okx://wallet/dapp/url?dappUrl=${encodedPageUrl}` },
    { id: 'trust', label: 'Trust Wallet', href: `https://link.trustwallet.com/open_url?coin_id=60&url=${encodedPageUrl}` },
  ];
}

export async function executeBrowserWalletTransfer(
  state: CheckoutState,
  lang: Lang,
  noWalletMessages: { evm: string; tron: string }
): Promise<string> {
  if (!state.contract_address || !state.receive_address) {
    throw new Error('Missing contract or receive address');
  }
  const decimals = state.decimals ?? 6;
  const rawAmount = decimalToRawBigInt(state.expected_amount, decimals);

  if (state.chain_family === 'tron') {
    const win = window as any;
    if (win.tronLink?.request) {
      await win.tronLink.request({ method: 'tron_requestAccounts' });
    }
    const tronWeb = win.tronWeb || win.tronLink?.tronWeb;
    if (!tronWeb || !tronWeb.ready) {
      throw new Error(noWalletMessages.tron);
    }
    const contract = await tronWeb.contract().at(state.contract_address);
    const txId = await contract.transfer(state.receive_address, rawAmount.toString()).send();
    return typeof txId === 'string' ? txId : String(txId);
  }

  const eth = (window as any).ethereum;
  if (!eth) {
    throw new Error(noWalletMessages.evm);
  }
  const accounts: string[] = await eth.request({ method: 'eth_requestAccounts' });
  if (!accounts?.length) {
    throw new Error('No wallet account authorized');
  }
  if (state.evm_chain_id && state.evm_chain_id > 0) {
    const targetHex = '0x' + state.evm_chain_id.toString(16);
    const currentChain = await eth.request({ method: 'eth_chainId' });
    if (String(currentChain).toLowerCase() !== targetHex.toLowerCase()) {
      try {
        await eth.request({
          method: 'wallet_switchEthereumChain',
          params: [{ chainId: targetHex }],
        });
      } catch (switchErr: any) {
        const code = switchErr?.code ?? switchErr?.data?.originalError?.code;
        if (code === 4902) {
          const known = KNOWN_EVM_CHAINS[state.evm_chain_id];
          if (known) {
            await eth.request({
              method: 'wallet_addEthereumChain',
              params: [{ chainId: targetHex, ...known }],
            });
          } else {
            throw new Error(
              lang === 'zh'
                ? `请先在钱包中添加 ${state.chain_name || state.chain} 网络 (Chain ID: ${state.evm_chain_id}) 后重试`
                : `Please add ${state.chain_name || state.chain} (Chain ID: ${state.evm_chain_id}) to your wallet first`
            );
          }
        } else {
          throw switchErr;
        }
      }
    }
  }

  const data = encodeERC20Transfer(state.receive_address, rawAmount);
  const txHash: string = await eth.request({
    method: 'eth_sendTransaction',
    params: [{ from: accounts[0], to: state.contract_address, data, value: '0x0' }],
  });
  return txHash;
}
