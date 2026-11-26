# ed25519-test.ps1 SCRIPT: appkatalog.ps1's own Ed25519 verification
# (Test-Ed25519, pure PowerShell: RFC 8032) against RFC 8032's test vectors
# (7.1, tests 1 to 3), each also changed (a signature's bit, the message, a
# signature's S past the group's order, a public key that is no point): the
# good ones verify, every changed one does not. Prints "ok ..." or
# "FAIL ..." lines; e2e/release/vm-windows.ps1 runs it in the Windows VM.
param([string]$Script)
$env:APPKATALOG_INSTALL_SOURCED = '1'
. $Script
function Hex([string]$text) {
	$bytes = New-Object byte[] ($text.Length / 2)
	for ($i = 0; $i -lt $bytes.Length; $i++) { $bytes[$i] = [Convert]::ToByte($text.Substring(2 * $i, 2), 16) }
	, $bytes
}
$vectors = @(
	@('d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a', '',
		'e5564300c360ac729086e2cc806e828a84877f1eb8e5d974d873e065224901555fb8821590a33bacc61e39701cf9b46bd25bf5f0595bbe24655141438e7a100b'),
	@('3d4017c3e843895a92b70aa74d1b7ebc9c982ccf2ec4968cc0cd55f12af4660c', '72',
		'92a009a9f0d4cab8720e820b5f642540a2b27b5416503f8fb3762223ebdb69da085ac1e43e15996e458f3613d0f11d8c387b2eaeb4302aeeb00d291612bb0c00'),
	@('fc51cd8e6218a1a38da47ed00230f0580816ed13ba3303ac5deb911548908025', 'af82',
		'6291d657deec24024827e69c3abe01a30ce548a284743a445e3680d7db5ac3ac18ff9b538d16f290ae67f760984dc6594a7c15e9716ed28dc027beceea1ec40a')
)
$n = 0
foreach ($v in $vectors) {
	$n++
	$public = Hex $v[0]; $message = Hex $v[1]; $signature = Hex $v[2]
	$started = Get-Date
	if (Test-Ed25519 $public $message $signature) { "ok   RFC 8032 test $n verifies ($([int]((Get-Date) - $started).TotalMilliseconds) ms)" } else { "FAIL RFC 8032 test $n does not verify" }
	$bad = [byte[]]$signature.Clone(); $bad[5] = $bad[5] -bxor 1
	if (Test-Ed25519 $public $message $bad) { "FAIL test ${n}: a changed signature verifies" } else { "ok   test ${n}: a changed signature does not verify" }
	$other = [byte[]]($message + [byte]0x41)
	if (Test-Ed25519 $public $other $signature) { "FAIL test ${n}: a changed message verifies" } else { "ok   test ${n}: a changed message does not verify" }
	$big = [byte[]]$signature.Clone(); $big[63] = $big[63] -bor 0x80 # S at least 2^255: past the order
	if (Test-Ed25519 $public $message $big) { "FAIL test ${n}: an S past the order verifies" } else { "ok   test ${n}: an S past the order does not verify" }
}
$none = [byte[]](,0xff * 32) # y >= p: no point
if (Test-Ed25519 $none (Hex '') (Hex $vectors[0][2])) { 'FAIL a public key that is no point verifies' } else { 'ok   a public key that is no point does not verify' }
