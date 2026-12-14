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
