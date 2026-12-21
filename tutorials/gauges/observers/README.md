# Observers and what sets them off

A Deployment with two observers: one keeps it paused while it's scaled to zero, the other labels its pods with the app's image tag, a write within the spec that sets off the first. Step through it to see what each observer observes, marked in the YAML, which statements call them, and each step an observer runs. Lesson [24](../../lessons/24-observers) explains them.
