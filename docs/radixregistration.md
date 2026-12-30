# RadixRegistration

The purpose of this CRD is to register an application with Radix and bootstrap the process.

## Sample definition

```yaml
apiVersion: radix.equinor.com/v1
kind: RadixRegistration
metadata:
  name: myapp
spec:
  appID: "01JZATE0C4S08NN83882S41ZTG"
  cloneURL: "git@github.com:equinor/myapp.git"
  configBranch: "main"
  adGroups: 
  - 1asddf33-1asdfa32-2asdfa43-12asdf3
  - werwwer3-asasfdfa-12a2f3-32asdf231
```

## Restricting allowed repositories

The admission webhook can restrict which repositories a RadixRegistration may use as `cloneURL`. The restriction is configured with `config.webhook.allowedCloneURLs` in the `radix-operator` Helm chart:

```yaml
config:
  webhook:
    allowedCloneURLs:
      - "git@github.com:my-org/"                # every repository owned by my-org
      - "git@github.com:someone/some-repo.git"  # only this repository
```

- An entry ending with `/` allows every repository of that owner.
- Any other entry allows exactly that repository.
- Entries are compared with `cloneURL` case-insensitively.
- An empty list disables the check, and every `cloneURL` is allowed.

The check runs when a RadixRegistration is created and every time it is updated. An existing RadixRegistration whose `cloneURL` is no longer allowed can therefore not be updated until the repository is moved or added to the list. It can still be deleted.

The chart fails to render if an entry is not on the form `git@github.com:<owner>/` or `git@github.com:<owner>/<repo>.git`.
