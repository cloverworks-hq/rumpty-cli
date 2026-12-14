package ssh

import "github.com/cloverworks-hq/rumpty-cli/internal/api"

func BuildSSHArgsForTest(proxyCommand string, session *api.CertResponse, opts *Options) []string {
	return buildSSHArgs(proxyCommand, session, opts)
}

func BuildProxyCommandForTest(sshBin string, session *api.CertResponse, keyPath, certPath string) string {
	return buildProxyCommand(sshBin, session, sessionFiles{keyPath: keyPath, certPath: certPath}, false)
}

func BuildProxyCommandWithKnownHostsForTest(sshBin string, session *api.CertResponse, keyPath, certPath, knownHosts string) string {
	return buildProxyCommand(sshBin, session, sessionFiles{keyPath: keyPath, certPath: certPath, edgeKnownHosts: knownHosts}, false)
}

func WriteSessionKeysForTest(key KeyPair, session *api.CertResponse) (keyPath, certPath, knownHosts string, cleanup func(), err error) {
	files, cleanup, err := writeSessionKeys(key, session)
	return files.keyPath, files.certPath, files.edgeKnownHosts, cleanup, err
}

func SSHRunErrorForTest(err error, sshStderr string, session *api.CertResponse) error {
	return sshRunError(err, sshStderr, session, nil)
}

func KnownHostsFileForTest() (string, error) {
	return knownHostsFile()
}

func NeedsListLookupForTest(ref string) bool {
	return needsListLookup(ref)
}

func ResetCertCacheForTest() {
	resetCertCacheForTest()
}

func ResetCertStoreForTest() error {
	return resetCertStoreForTest()
}

func PutCertCacheForTest(apiURL, workspace, vmSlug, guestUser string, key KeyPair, session *api.CertResponse) {
	sessionCache.put(apiURL, workspace, vmSlug, guestUser, key, session)
}

func GetCertCacheForTest(apiURL, workspace, vmSlug, guestUser string) (KeyPair, api.CertResponse, bool) {
	return sessionCache.get(apiURL, workspace, vmSlug, guestUser)
}

func BuildRsyncArgsForTest(rsyncSSHWrapper string, session *api.CertResponse, paths CopyPaths, opts *Options) []string {
	return buildRsyncArgs(rsyncSSHWrapper, session, paths, opts, "")
}

func BuildRsyncArgsWithProgressForTest(rsyncSSHWrapper string, session *api.CertResponse, paths CopyPaths, progressFlag string) []string {
	return buildRsyncArgs(rsyncSSHWrapper, session, paths, nil, progressFlag)
}

func ProgressFlagForVersionForTest(versionOutput string) string {
	return progressFlagForVersion(versionOutput)
}

func WriteRsyncSSHWrapperForTest(dir, sshBin, proxyCommand string, opts *Options) (string, error) {
	return writeRsyncSSHWrapper(dir, sshBin, proxyCommand, opts)
}

func RsyncMissingOnRemoteForTest(output string) bool {
	return rsyncMissingOnRemote(output)
}

func CopyRecursiveForTest(paths CopyPaths, flag bool) bool {
	return copyRecursive(paths, flag)
}

func BuildSCPArgsForTest(proxyCommand string, session *api.CertResponse, paths CopyPaths, opts *Options, recursive bool) (src, dest string, args []string) {
	return buildSCPArgs(proxyCommand, session, paths, opts, recursive)
}

func ShellQuoteForTest(s string) string { return shellQuote(s) }

func PosixQuoteForTest(s string) string { return posixQuote(s) }

func ValidateSessionForTest(s *api.CertResponse) error { return validateSession(s) }

func CertKeyAccountForTest(apiURL, workspace, vmSlug, guestUser string) string {
	return certKeyAccount(apiURL, workspace, vmSlug, guestUser)
}

func CertStorePathForTest() (string, error) { return certStorePath() }

func LegacyCertKeyAccountForTest(apiURL, workspace, vmSlug, guestUser string) string {
	return legacyCertKeyAccount(apiURL, workspace, vmSlug, guestUser)
}
