# Module simple-ganty 

Provide a description of the purpose of the module and any relevant information.

## Model cjnj193:simple-ganty:gantry

This model provides a simple gantry configuration that can only move between two ends of the gantry. This is useful for gantries that use unencoded motors.

### Configuration
The following attribute template can be used to configure this model:

```json
{
    "motor":              <string>,
		"board":              <string>,
		"limit_pins":         [<string>, <string>],
		"negative_limit_pin": <string>, // auto populates with calibrate state
		"positive_limit_pin": <string>, // auto populates with calibrate state
		"motor_power":         <float64>,
}
```

#### States

| Name          | Gettable   | Settable | Description                |
|---------------|--------|-----------|----------------------------|
| `unknown arm location` | yes | no | The gantry currently is unaware of its position. If the state machine is here set the position to **positive limit** or **negative limit**, or **calibrate** if you have not done so yet |
| `calibrate` | no | yes | set the gantry to this position to calibrate the limit switches. This will update the config with **negative_limit_pin** and **positive_limit_pin** if successful. |
| `negative limit` | yes | yes | tell the gantry to move to the negative limit switch |
| `positive limit` | yes | yes | tell the gantry to move to the positive limit switch |
| `check state again` | no | yes | tell the gantry to check if its at a limit switch |

#### Attributes

The following attributes are available for this model:

| Name          | Type   | Inclusion | Description                |
|---------------|--------|-----------|----------------------------|
| `motor` | string  | Required  | motor you wish to control |
| `board` | string  | Required  | board the limit switches are configured on |
| `limit_pins` | []string  | Required  | pin names for limit switches. Can be replaced by having both **negative_limit_pin** and **positive_limit_pin** configured |
| `negative_limit_pin` | string  | Optional  | Limit switch pin for the "negative" direction of the motor. Is automatically configured by **calibrate** |
| `positive_limit_pin` | string  | Optional  | Limit switch pin for the "positive" direction of the motor. Is automatically configured by **calibrate** |
| `motor_power` | float64 | Optional  | sets the power you wish the motor to spin at. **Default 0.5**. You can also use the DoCommand **set_power** |

### DoCommand

#### set_power DoCommand

`set_power` updates the desired power of the motor without reconfiguring. This will not persist across restarts unless **calibrate** is run again.

```json
{
  "set_power": <float64>
}
```
